// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Command reindex-vote-responses reindexes vote responses. It asks OpenSearch which vote_response
// documents are indexed, then re-puts each one's itx-poll-vote record in the v1-objects KV bucket,
// so the voting consumer reprocesses it through the live handler (indexer message, vote_response
// owner tuple, vote participant tuple). Same approach as reindex_meetings in lfx-v2-meeting-service.
//
// With -votes it reindexes votes instead: it reads the indexed vote documents and re-puts each
// one's itx-poll record, so the vote handler re-indexes the vote with its current fields.
// -poll-type limits that to one poll type.
//
// It is a dry run unless -apply is passed:
//
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses                # report only
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -vote-uid <u>  # one vote, report only
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -apply         # replay everything
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -pseudo-anonymous-only -apply  # redact pseudo-anonymous ballots
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -votes -poll-type majority -list  # list Majority votes, report only
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -votes -vote-uid <u> -apply      # replay one vote
//	NATS_URL=nats://localhost:4222 OPENSEARCH_URL=http://localhost:9200 reindex-vote-responses -votes -poll-type majority -apply # replay every Majority vote
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	natsURL := flag.String("nats-url", getEnv("NATS_URL", "nats://127.0.0.1:4222"), "NATS server URL (env NATS_URL)")
	osURL := flag.String("opensearch-url", getEnv("OPENSEARCH_URL", "http://localhost:9200"), "OpenSearch base URL (env OPENSEARCH_URL)")
	apply := flag.Bool("apply", false, "re-put the records; without it nothing is written")
	voteUID := flag.String("vote-uid", "", "limit the replay to one vote's responses, or with -votes to that vote (v2 UID)")
	rate := flag.Int("rate", defaultRatePerSecond, "max records re-put per second")
	skipReindexed := flag.Bool("skip-reindexed", false, "skip responses already on the new access check, to resume an interrupted run (not for the pass after enabling participant grants)")
	pseudoAnonymousOnly := flag.Bool("pseudo-anonymous-only", false, "replay only responses whose parent vote is pseudo-anonymous (missing flag counts as pseudo-anonymous)")
	votes := flag.Bool("votes", false, "replay indexed votes' itx-poll records instead of vote responses")
	pollType := flag.String("poll-type", "", "with -votes, replay only votes of this poll_type, e.g. majority")
	list := flag.Bool("list", false, "print the key of every record that would be replayed")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := nats.Connect(*natsURL)
	if err != nil {
		return fmt.Errorf("failed to connect to NATS: %w", err)
	}
	defer conn.Close()

	js, err := jetstream.New(conn)
	if err != nil {
		return fmt.Errorf("failed to create JetStream context: %w", err)
	}

	opts := options{
		OpenSearchURL: *osURL,
		Apply:         *apply,
		VoteUID:       *voteUID,
		RatePerSecond: *rate,
		SkipReindexed: *skipReindexed,

		PseudoAnonymousOnly: *pseudoAnonymousOnly,
		Votes:               *votes,
		PollType:            *pollType,
	}
	if *list {
		opts.OnEligible = func(key string) { fmt.Println(key) }
	}

	res, err := reindexPostgres(ctx, js, opts, logger)

	if res != nil {
		mode := "DRY RUN (pass -apply to write)"
		if *apply {
			mode = "APPLIED"
		}
		fmt.Printf("\n%s\n", mode)
		fmt.Printf("  indexed documents scanned:     %d\n", res.Scanned)
		fmt.Printf("  duplicate object_id:           %d\n", res.Duplicates)
		fmt.Printf("  skipped, no object_id:         %d\n", res.SkippedNoID)
		fmt.Printf("  skipped, other vote:           %d\n", res.SkippedOther)
		fmt.Printf("  skipped, already reindexed:    %d\n", res.SkippedReindexed)
		fmt.Printf("  indexed but not in v1-objects: %d\n", res.NotFound)
		fmt.Printf("  skipped, undecodable record:   %d\n", res.Undecodable)
		fmt.Printf("  skipped, soft-deleted:         %d\n", res.SkippedDeleted)
		fmt.Printf("  skipped, never processed:      %d\n", res.SkippedNoMap)
		fmt.Printf("  skipped, tombstoned mapping:   %d\n", res.SkippedTomb)
		fmt.Printf("  skipped, parent not mapped:    %d\n", res.SkippedNoParent)
		fmt.Printf("  skipped, named vote:           %d\n", res.SkippedNamed)
		fmt.Printf("  skipped, other poll type:      %d\n", res.SkippedPollType)
		fmt.Printf("  records to replay:             %d\n", res.Eligible)
		if *apply {
			fmt.Printf("  re-put:                        %d\n", res.Replayed)
			fmt.Printf("  conflicts (changed upstream):  %d\n", res.Conflicts)
			fmt.Printf("  failed:                        %d\n", res.Failed)
		}
	}
	return err
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
