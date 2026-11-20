// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-voting-service/internal/infrastructure/eventstate"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

// reindex keeps existing source/HTTP test fixtures independent of a live PG
// instance; production reindexPostgres always opens verified Postgres state.
func reindex(ctx context.Context, js jetstream.JetStream, opts options, logger *slog.Logger) (*result, error) {
	if js == nil {
		return reindexWithState(ctx, js, opts, logger, nil)
	}
	kv, err := js.KeyValue(ctx, "v1-mappings")
	if err != nil {
		return nil, err
	}
	return reindexWithState(ctx, js, opts, logger, kv)
}

type fixture struct {
	conn       *nats.Conn
	js         jetstream.JetStream
	objectsKV  jetstream.KeyValue
	mappingsKV jetstream.KeyValue
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	// Keep retried reads fast; the production delays are seconds.
	orig := readRetryDelays
	readRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { readRetryDelays = orig })

	ns, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir()})
	require.NoError(t, err)
	go ns.Start()
	require.True(t, ns.ReadyForConnections(4*time.Second), "NATS server not ready")
	t.Cleanup(ns.Shutdown)

	conn, err := nats.Connect(ns.ClientURL())
	require.NoError(t, err)
	t.Cleanup(conn.Close)

	js, err := jetstream.New(conn)
	require.NoError(t, err)

	ctx := context.Background()
	objectsKV, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "v1-objects"})
	require.NoError(t, err)
	mappingsKV, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "v1-mappings"})
	require.NoError(t, err)

	return &fixture{conn: conn, js: js, objectsKV: objectsKV, mappingsKV: mappingsKV}
}

func (f *fixture) putResponse(t *testing.T, id string, rec map[string]any) {
	t.Helper()
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	_, err = f.objectsKV.Put(context.Background(), "itx-poll-vote."+id, data)
	require.NoError(t, err)
}

func (f *fixture) putPoll(t *testing.T, pollID string, rec map[string]any) {
	t.Helper()
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	_, err = f.objectsKV.Put(context.Background(), "itx-poll."+pollID, data)
	require.NoError(t, err)
}

func (f *fixture) mapVote(t *testing.T, pollID, value string) {
	t.Helper()
	_, err := f.mappingsKV.Put(context.Background(), "vote."+pollID, []byte(value))
	require.NoError(t, err)
}

func (f *fixture) mapResponse(t *testing.T, id, value string) {
	t.Helper()
	_, err := f.mappingsKV.Put(context.Background(), "vote_response."+id, []byte(value))
	require.NoError(t, err)
}

func (f *fixture) revision(t *testing.T, key string) uint64 {
	t.Helper()
	entry, err := f.objectsKV.Get(context.Background(), key)
	require.NoError(t, err)
	return entry.Revision()
}

// seedRecords writes one record per shape the reindex must handle and returns the keys that
// should be replayed.
func (f *fixture) seedRecords(t *testing.T) []string {
	f.mapVote(t, "vote-1", "1")
	f.mapVote(t, "vote-gone", "!del")

	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
	f.mapResponse(t, "r1", "1")
	f.putResponse(t, "r2", map[string]any{"poll_id": "vote-1", "username": ""}) // email-only voters are replayed too: their index must be fixed
	f.mapResponse(t, "r2", "1")
	f.putResponse(t, "r3", map[string]any{"poll_id": "vote-1", "username": "bob"}) // never processed: no response mapping
	f.putResponse(t, "r4", map[string]any{"poll_id": "vote-1", "username": "carol", "_sdc_deleted_at": "2026"})
	f.mapResponse(t, "r4", "1")
	f.putResponse(t, "r5", map[string]any{"poll_id": "vote-1", "username": "dave"})
	f.mapResponse(t, "r5", "!del") // response already deleted
	f.putResponse(t, "r6", map[string]any{"poll_id": "vote-gone", "username": "erin"})
	f.mapResponse(t, "r6", "1") // parent tombstoned
	f.putResponse(t, "r7", map[string]any{"poll_id": "vote-unmapped", "username": "frank"})
	f.mapResponse(t, "r7", "1") // parent never mapped

	return []string{"itx-poll-vote.r1", "itx-poll-vote.r2"}
}

// osHit is an indexed vote_response document as the OpenSearch scroll returns it.
func osHit(objectID, voteUID string) map[string]any {
	return map[string]any{
		"_id": "vote_response:" + objectID,
		"_source": map[string]any{
			"object_id": objectID,
			"data":      map[string]any{"vote_uid": voteUID, "poll_id": voteUID},
		},
	}
}

// osVoteHit is an indexed vote document as the OpenSearch scroll returns it.
func osVoteHit(objectID string) map[string]any {
	return map[string]any{
		"_id": "vote:" + objectID,
		"_source": map[string]any{
			"object_id": objectID,
			"data":      map[string]any{"vote_uid": objectID, "poll_id": objectID},
		},
	}
}

// osHitChecked is osHit with the document's indexed access check.
func osHitChecked(objectID, voteUID, check string) map[string]any {
	h := osHit(objectID, voteUID)
	h["_source"].(map[string]any)["access_check_query"] = check
	return h
}

type osStub struct {
	URL string

	mu           sync.Mutex
	deleteScroll []string // scroll_id of each DELETE /_search/scroll
	keepAlives   []string // the scroll keep-alive sent with the search and every scroll request
	searches     []string // body of each POST /resources/_search
}

func (s *osStub) searchBodies() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.searches...)
}

func (s *osStub) scrollKeepAlives() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.keepAlives...)
}

func (s *osStub) deletedScrollIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleteScroll...)
}

// newOpenSearchStub serves the scroll API: the first search returns pages[0], each scroll call the
// next page, and an empty page ends it. failPageAt makes that (0-based) scroll page return a 500.
// extra lets a test add fields (timed_out, _shards) to every response.
func newOpenSearchStub(t *testing.T, failPageAt int, extra map[string]any, pages ...[]map[string]any) *osStub {
	t.Helper()
	stub := &osStub{}
	next := 0

	respond := func(w http.ResponseWriter) {
		if next == failPageAt {
			next++
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		hits := []map[string]any{}
		if next < len(pages) {
			hits = pages[next]
		}
		next++
		body := map[string]any{"_scroll_id": "scroll-1", "hits": map[string]any{"hits": hits}}
		for k, v := range extra {
			body[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(body))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/resources/_search":
			raw, _ := io.ReadAll(r.Body)
			stub.searches = append(stub.searches, string(raw))
			stub.keepAlives = append(stub.keepAlives, r.URL.Query().Get("scroll"))
			respond(w)
		case r.Method == http.MethodPost && r.URL.Path == "/_search/scroll":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]string
			_ = json.Unmarshal(raw, &body)
			stub.keepAlives = append(stub.keepAlives, body["scroll"])
			respond(w)
		case r.Method == http.MethodDelete && r.URL.Path == "/_search/scroll":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]string
			_ = json.Unmarshal(raw, &body)
			stub.deleteScroll = append(stub.deleteScroll, body["scroll_id"])
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	stub.URL = srv.URL
	return stub
}

// indexedPages lists every seeded response as indexed, split over two scroll pages, plus the
// shapes that only exist in the index: a duplicate, a document with no object_id, and a response
// that is indexed but has no record in v1-objects.
func indexedPages() [][]map[string]any {
	return [][]map[string]any{
		{osHit("r1", "vote-1"), osHit("r2", "vote-1"), osHit("r3", "vote-1"), osHit("r4", "vote-1")},
		{osHit("r5", "vote-1"), osHit("r6", "vote-gone"), osHit("r7", "vote-unmapped"),
			osHit("r1", "vote-1"), osHit("", "vote-1"), osHit("ghost", "vote-1")},
	}
}

func collect(keys *[]string) func(string) {
	return func(k string) { *keys = append(*keys, k) }
}

func TestReindex_DryRunWritesNothing(t *testing.T) {
	f := newFixture(t)
	want := f.seedRecords(t)
	before := f.revision(t, want[0])
	stub := newOpenSearchStub(t, -1, nil, indexedPages()...)

	var keys []string
	res, err := reindex(context.Background(), f.js, options{OpenSearchURL: stub.URL, OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, before, f.revision(t, want[0]), "dry run must not re-put")
	assert.ElementsMatch(t, want, keys)
	assert.Equal(t, 10, res.Scanned, "every indexed document across both scroll pages")
	assert.Equal(t, 1, res.Duplicates)
	assert.Equal(t, 1, res.SkippedNoID)
	assert.Equal(t, 1, res.NotFound)
	assert.Equal(t, 2, res.Eligible)
	assert.Equal(t, 1, res.SkippedNoMap)
	assert.Equal(t, 1, res.SkippedDeleted)
	assert.Equal(t, 1, res.SkippedTomb)
	assert.Equal(t, 2, res.SkippedNoParent)
	assert.Zero(t, res.Replayed)
}

// v1-objects holds every v1 object type; the reindex must only touch the responses OpenSearch lists.
func TestReindex_OnlyTouchesIndexedResponses(t *testing.T) {
	f := newFixture(t)
	f.mapVote(t, "vote-1", "1")
	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
	f.mapResponse(t, "r1", "1")
	// processed and eligible, but not in the index: not this tool's job
	f.putResponse(t, "r2", map[string]any{"poll_id": "vote-1", "username": "bob"})
	f.mapResponse(t, "r2", "1")
	_, err := f.objectsKV.Put(context.Background(), "itx-zoom-meetings-v2.m1", []byte(`{"id":"m1"}`))
	require.NoError(t, err)
	r2Before := f.revision(t, "itx-poll-vote.r2")
	meetingBefore := f.revision(t, "itx-zoom-meetings-v2.m1")

	stub := newOpenSearchStub(t, -1, nil, []map[string]any{osHit("r1", "vote-1")})
	var keys []string
	_, err = reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Apply: true, RatePerSecond: 1000, OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, []string{"itx-poll-vote.r1"}, keys)
	assert.Equal(t, r2Before, f.revision(t, "itx-poll-vote.r2"))
	assert.Equal(t, meetingBefore, f.revision(t, "itx-zoom-meetings-v2.m1"))
}

func TestReindex_ApplyRePutsEligibleRecordsWithTheirOwnBytes(t *testing.T) {
	f := newFixture(t)
	want := f.seedRecords(t)
	skipped := f.revision(t, "itx-poll-vote.r3")
	beforeValue, err := f.objectsKV.Get(context.Background(), want[0])
	require.NoError(t, err)
	stub := newOpenSearchStub(t, -1, nil, indexedPages()...)

	// What the voting consumer would see: messages on the subject it filters on.
	var mu sync.Mutex
	var seen []string
	sub, err := f.conn.Subscribe("$KV.v1-objects.itx-poll-vote.>", func(m *nats.Msg) {
		mu.Lock()
		seen = append(seen, m.Subject)
		mu.Unlock()
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	require.NoError(t, f.conn.Flush())

	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Apply: true, RatePerSecond: 1000}, slog.Default())
	require.NoError(t, err)
	time.Sleep(200 * time.Millisecond)

	assert.Equal(t, 2, res.Replayed)
	assert.Zero(t, res.Conflicts)
	assert.Zero(t, res.Failed)

	afterValue, err := f.objectsKV.Get(context.Background(), want[0])
	require.NoError(t, err)
	assert.Greater(t, afterValue.Revision(), beforeValue.Revision(), "a new revision triggers the consumer")
	assert.Equal(t, beforeValue.Value(), afterValue.Value(), "bytes must be unchanged")
	assert.Equal(t, skipped, f.revision(t, "itx-poll-vote.r3"), "records that are not eligible are untouched")

	mu.Lock()
	defer mu.Unlock()
	assert.ElementsMatch(t, []string{"$KV.v1-objects." + want[0], "$KV.v1-objects." + want[1]}, seen)
}

func TestReindex_VoteUIDFilterUsesTheIndexedVote(t *testing.T) {
	f := newFixture(t)
	f.mapVote(t, "vote-1", "1")
	f.mapVote(t, "vote-2", "1")
	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
	f.mapResponse(t, "r1", "1")
	f.putResponse(t, "r2", map[string]any{"poll_id": "vote-2", "username": "bob"})
	f.mapResponse(t, "r2", "1")
	stub := newOpenSearchStub(t, -1, nil, []map[string]any{osHit("r1", "vote-1"), osHit("r2", "vote-2")})

	var keys []string
	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, VoteUID: "vote-2", OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, []string{"itx-poll-vote.r2"}, keys)
	assert.Equal(t, 1, res.SkippedOther)
}

func TestReindex_FailsWhenOpenSearchIsUnavailable(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	_, err := reindex(context.Background(), f.js, options{OpenSearchURL: srv.URL}, slog.Default())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "OpenSearch")
}

// A partial OpenSearch result is a subset of the documents; treating it as complete would leave
// some responses unprocessed while the run looks successful.
func TestReindex_FailsOnAPartialOpenSearchResult(t *testing.T) {
	tests := map[string]map[string]any{
		"timed out":     {"timed_out": true},
		"failed shards": {"_shards": map[string]any{"failed": 1}},
	}
	for name, extra := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.mapVote(t, "vote-1", "1")
			f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
			f.mapResponse(t, "r1", "1")
			stub := newOpenSearchStub(t, -1, extra, []map[string]any{osHit("r1", "vote-1")})

			_, err := reindex(context.Background(), f.js, options{OpenSearchURL: stub.URL}, slog.Default())

			require.Error(t, err)
			assert.Contains(t, err.Error(), "partial result")
		})
	}
}

// After a failed page fetch the scroll must still be released with the last valid ID, not "".
func TestReindex_ReleasesTheScrollWithTheLastGoodID(t *testing.T) {
	f := newFixture(t)
	f.mapVote(t, "vote-1", "1")
	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
	f.mapResponse(t, "r1", "1")
	// page 0 (the search) succeeds, page 1 (the first scroll call) fails
	stub := newOpenSearchStub(t, 1, nil, []map[string]any{osHit("r1", "vote-1")})

	_, err := reindex(context.Background(), f.js, options{OpenSearchURL: stub.URL}, slog.Default())

	require.Error(t, err)
	assert.Equal(t, []string{"scroll-1"}, stub.deletedScrollIDs())
}

// failingKV fails Get for one key with a non-"not found" error, like a NATS timeout would.
type failingKV struct {
	jetstream.KeyValue
	failKey string
}

func (k failingKV) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	if key == k.failKey {
		return nil, errors.New("nats: timeout")
	}
	return k.KeyValue.Get(ctx, key)
}

// A read that keeps failing (after retries) must abort the run, not be counted as "never
// processed" (and, for the parent vote, cached as unmapped so every later response of that vote is
// silently skipped).
func TestReindex_APersistentReadErrorAbortsTheRun(t *testing.T) {
	tests := map[string]string{
		"response mapping": "vote_response.r1",
		"parent mapping":   "vote.vote-1",
		"record":           "itx-poll-vote.r1",
	}
	for name, failKey := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.mapVote(t, "vote-1", "1")
			f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
			f.mapResponse(t, "r1", "1")

			res := &result{}
			r := &runner{
				objectsKV:  failingKV{KeyValue: f.objectsKV, failKey: failKey},
				mappingsKV: failingKV{KeyValue: f.mappingsKV, failKey: failKey},
				res:        res,
				logger:     slog.Default(),
				seen:       map[string]bool{},
				parentOK:   map[string]bool{},
			}

			err := r.process(context.Background(), openSearchHit{Source: openSearchSource{ObjectID: "r1"}})

			require.Error(t, err)
			assert.Contains(t, err.Error(), "nats: timeout")
			assert.Contains(t, err.Error(), "after 4 attempts")
			assert.Zero(t, res.SkippedNoMap)
			assert.Zero(t, res.SkippedNoParent)
			assert.Zero(t, res.NotFound)
			assert.Empty(t, r.parentOK, "a failed read must not be cached as an answer")
		})
	}
}

// The bucket is written by the upstream sync; a stale replay must never overwrite newer data.
func TestReplayRecord_DoesNotOverwriteARecordChangedSinceItWasRead(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})

	stale, err := f.objectsKV.Get(ctx, "itx-poll-vote.r1")
	require.NoError(t, err)

	newer := []byte(`{"poll_id":"vote-1","username":"alice","vote_status":"ended"}`)
	_, err = f.objectsKV.Put(ctx, "itx-poll-vote.r1", newer)
	require.NoError(t, err)

	err = replayRecord(ctx, f.objectsKV, stale)
	require.ErrorIs(t, err, jetstream.ErrKeyExists)

	current, err := f.objectsKV.Get(ctx, "itx-poll-vote.r1")
	require.NoError(t, err)
	assert.Equal(t, newer, current.Value(), "the newer upstream write must survive")
}

// The next page is requested only after the current page's records are re-put, which takes
// pageSize / rate seconds. The scroll must outlive that, or a throttled run dies before page two.
func TestScrollKeepAlive_OutlivesAPageAtTheConfiguredRate(t *testing.T) {
	tests := []struct {
		rate int
		want string
	}{
		{rate: 1, want: "520s"},    // 200s per page, doubled, plus the 2m floor
		{rate: 50, want: "128s"},   // the default: 4s per page
		{rate: 0, want: "128s"},    // unset falls back to the default rate
		{rate: 1000, want: "122s"}, // a page takes under a second
	}
	for _, tt := range tests {
		got := scrollKeepAlive(tt.rate)
		assert.Equal(t, tt.want, got, "rate %d", tt.rate)

		d, err := time.ParseDuration(got)
		require.NoError(t, err)
		rate := tt.rate
		if rate <= 0 {
			rate = defaultRatePerSecond
		}
		pageTime := time.Duration((openSearchPageSize+rate-1)/rate) * time.Second
		assert.Greater(t, d, pageTime, "rate %d: the scroll must outlive a full page", tt.rate)
	}
}

func TestReindex_SendsTheRateDerivedKeepAliveOnEveryScrollRequest(t *testing.T) {
	f := newFixture(t)
	f.seedRecords(t)
	stub := newOpenSearchStub(t, -1, nil, indexedPages()...)

	_, err := reindex(context.Background(), f.js, options{OpenSearchURL: stub.URL, RatePerSecond: 1}, slog.Default())
	require.NoError(t, err)

	got := stub.scrollKeepAlives()
	require.GreaterOrEqual(t, len(got), 3, "the search plus one scroll request per further page")
	for _, k := range got {
		assert.Equal(t, "520s", k)
	}
}

// flakyKV fails the first n Gets of one key with a transient error, then reads normally.
type flakyKV struct {
	jetstream.KeyValue
	key   string
	n     int
	calls int
}

func (k *flakyKV) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	if key == k.key {
		k.calls++
		if k.calls <= k.n {
			return nil, errors.New("nats: timeout")
		}
	}
	return k.KeyValue.Get(ctx, key)
}

// One timeout in a long run must not abort it: the read is retried and the run carries on.
func TestReindex_ATransientReadErrorIsRetried(t *testing.T) {
	f := newFixture(t)
	f.mapVote(t, "vote-1", "1")
	f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
	f.mapResponse(t, "r1", "1")

	flaky := &flakyKV{KeyValue: f.mappingsKV, key: "vote_response.r1", n: 2}
	res := &result{}
	r := &runner{
		objectsKV: f.objectsKV, mappingsKV: flaky, res: res, logger: slog.Default(),
		seen: map[string]bool{}, parentOK: map[string]bool{},
	}

	err := r.process(context.Background(), openSearchHit{Source: openSearchSource{ObjectID: "r1"}})

	require.NoError(t, err)
	assert.Equal(t, 3, flaky.calls, "two failures, then the successful read")
	assert.Equal(t, 1, res.Eligible)
	assert.Zero(t, res.SkippedNoMap, "a retried read that then succeeds is a normal record, not a skip")
}

// "Not found" is an answer, not an error: it is never retried.
func TestGetEntry_DoesNotRetryAMissingKey(t *testing.T) {
	f := newFixture(t)
	counting := &flakyKV{KeyValue: f.mappingsKV, key: "vote.missing", n: 0}

	_, found, err := getEntry(context.Background(), counting, "vote.missing", slog.Default())

	require.NoError(t, err)
	assert.False(t, found)
	assert.Equal(t, 1, counting.calls, "a missing key is read once")
}

// An interrupted run is resumed by skipping what is already on the new check; documents still on
// the old check, and those with no access check at all, are processed.
func TestReindex_SkipReindexedSkipsOnlyDocumentsOnTheNewCheck(t *testing.T) {
	f := newFixture(t)
	f.mapVote(t, "vote-1", "1")
	for _, id := range []string{"r1", "r2", "r3"} {
		f.putResponse(t, id, map[string]any{"poll_id": "vote-1", "username": "u-" + id})
		f.mapResponse(t, id, "1")
	}
	pages := []map[string]any{
		osHitChecked("r1", "vote-1", "vote_response:r1#auditor"), // done
		osHitChecked("r2", "vote-1", "vote:vote-1#viewer"),       // old
		osHit("r3", "vote-1"), // no access check indexed
	}

	t.Run("on", func(t *testing.T) {
		stub := newOpenSearchStub(t, -1, nil, pages)
		var keys []string
		res, err := reindex(context.Background(), f.js,
			options{OpenSearchURL: stub.URL, SkipReindexed: true, OnEligible: collect(&keys)}, slog.Default())
		require.NoError(t, err)

		assert.ElementsMatch(t, []string{"itx-poll-vote.r2", "itx-poll-vote.r3"}, keys)
		assert.Equal(t, 1, res.SkippedReindexed)
	})

	// The pass after enabling participant grants must re-put everything, including what is already
	// on the new check, so the flag is off by default.
	t.Run("off by default", func(t *testing.T) {
		stub := newOpenSearchStub(t, -1, nil, pages)
		var keys []string
		res, err := reindex(context.Background(), f.js,
			options{OpenSearchURL: stub.URL, OnEligible: collect(&keys)}, slog.Default())
		require.NoError(t, err)

		assert.ElementsMatch(t, []string{"itx-poll-vote.r1", "itx-poll-vote.r2", "itx-poll-vote.r3"}, keys)
		assert.Zero(t, res.SkippedReindexed)
	})
}

// The remediation pass replays only pseudo-anonymous votes' responses so the live handler
// re-indexes them without ballot data. It fails closed like the handler: a parent poll record
// missing the flag, or missing entirely, counts as pseudo-anonymous and is replayed.
func TestReindex_PseudoAnonymousOnlySkipsNamedVotes(t *testing.T) {
	f := newFixture(t)
	f.putPoll(t, "vote-pseudo", map[string]any{"poll_id": "vote-pseudo", "pseudo_anonymity": true})
	f.putPoll(t, "vote-named", map[string]any{"poll_id": "vote-named", "pseudo_anonymity": false})
	f.putPoll(t, "vote-noflag", map[string]any{"poll_id": "vote-noflag"})
	// vote-norecord has no itx-poll record at all.

	responses := map[string]string{
		"r-pseudo":   "vote-pseudo",
		"r-named-1":  "vote-named",
		"r-named-2":  "vote-named", // second response on the same poll exercises the per-poll cache
		"r-noflag":   "vote-noflag",
		"r-norecord": "vote-norecord",
	}
	var pages []map[string]any
	for _, pollID := range []string{"vote-pseudo", "vote-named", "vote-noflag", "vote-norecord"} {
		f.mapVote(t, pollID, "1")
	}
	for id, pollID := range responses {
		f.putResponse(t, id, map[string]any{"poll_id": pollID, "username": "u-" + id})
		f.mapResponse(t, id, "1")
		pages = append(pages, osHit(id, pollID))
	}

	t.Run("on", func(t *testing.T) {
		stub := newOpenSearchStub(t, -1, nil, pages)
		var keys []string
		res, err := reindex(context.Background(), f.js,
			options{OpenSearchURL: stub.URL, PseudoAnonymousOnly: true, OnEligible: collect(&keys)}, slog.Default())
		require.NoError(t, err)

		assert.ElementsMatch(t, []string{"itx-poll-vote.r-pseudo", "itx-poll-vote.r-noflag", "itx-poll-vote.r-norecord"}, keys)
		assert.Equal(t, 2, res.SkippedNamed)
		assert.Equal(t, 3, res.Eligible)
	})

	t.Run("off by default", func(t *testing.T) {
		stub := newOpenSearchStub(t, -1, nil, pages)
		var keys []string
		res, err := reindex(context.Background(), f.js,
			options{OpenSearchURL: stub.URL, OnEligible: collect(&keys)}, slog.Default())
		require.NoError(t, err)

		assert.Len(t, keys, len(responses))
		assert.Zero(t, res.SkippedNamed)
	})

	// Skipping documents already on the new access check would leave their ballot data in place.
	t.Run("rejects skip-reindexed", func(t *testing.T) {
		stub := newOpenSearchStub(t, -1, nil, pages)
		res, err := reindex(context.Background(), f.js,
			options{OpenSearchURL: stub.URL, PseudoAnonymousOnly: true, SkipReindexed: true}, slog.Default())
		require.ErrorContains(t, err, "-skip-reindexed")
		assert.Nil(t, res)
	})
}

// A privacy replay cannot replace documents stored under historical IDs. Every hit must be
// checked, even when its object_id was already replayed from an earlier hit or scroll page.
func TestReindex_PseudoAnonymousOnlyRejectsNoncanonicalCopies(t *testing.T) {
	for _, apply := range []bool{false, true} {
		for _, shape := range []string{"legacy only", "duplicate same page", "duplicate later page", "missing document ID"} {
			t.Run(fmt.Sprintf("apply=%t/%s", apply, shape), func(t *testing.T) {
				f := newFixture(t)
				f.mapVote(t, "vote-1", "1")
				f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
				f.mapResponse(t, "r1", "1")
				before := f.revision(t, "itx-poll-vote.r1")
				legacy := osHit("r1", "vote-1")
				legacy["_id"] = "historical-r1"
				pages := [][]map[string]any{{legacy}}
				switch shape {
				case "duplicate same page":
					pages = [][]map[string]any{{osHit("r1", "vote-1"), legacy}}
				case "duplicate later page":
					pages = [][]map[string]any{{osHit("r1", "vote-1")}, {legacy}}
				case "missing document ID":
					delete(legacy, "_id")
				}
				stub := newOpenSearchStub(t, -1, nil, pages...)

				res, err := reindex(context.Background(), f.js, options{
					OpenSearchURL: stub.URL, PseudoAnonymousOnly: true, Apply: apply, RatePerSecond: 1000,
				}, slog.Default())

				require.ErrorContains(t, err, "noncanonical OpenSearch document")
				assert.Contains(t, err.Error(), `object_id="r1"`)
				assert.Contains(t, err.Error(), "separately remove or redact")
				assert.Zero(t, res.Duplicates, "the unsafe copy must not be hidden by deduplication")
				if apply && (shape == "duplicate same page" || shape == "duplicate later page") {
					assert.Equal(t, 1, res.Replayed, "an abort may follow earlier canonical replays")
				} else {
					assert.Zero(t, res.Replayed)
					assert.Equal(t, before, f.revision(t, "itx-poll-vote.r1"))
				}
				assert.Equal(t, []string{"scroll-1"}, stub.deletedScrollIDs())
			})
		}
	}
}

func TestReindex_NoncanonicalCopiesRespectModeAndVoteScope(t *testing.T) {
	for _, privacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("privacy=%t", privacy), func(t *testing.T) {
			f := newFixture(t)
			f.mapVote(t, "vote-1", "1")
			f.putResponse(t, "r1", map[string]any{"poll_id": "vote-1", "username": "alice"})
			f.mapResponse(t, "r1", "1")
			legacy := osHit("r1", "vote-1")
			legacy["_id"] = "historical-r1"
			stub := newOpenSearchStub(t, -1, nil, []map[string]any{legacy})
			opts := options{OpenSearchURL: stub.URL, PseudoAnonymousOnly: privacy}
			if privacy {
				opts.VoteUID = "another-vote"
			}

			res, err := reindex(context.Background(), f.js, opts, slog.Default())

			require.NoError(t, err)
			if privacy {
				assert.Equal(t, 1, res.SkippedOther)
				assert.Zero(t, res.Eligible)
			} else {
				assert.Equal(t, 1, res.Eligible, "default replay retains its existing behavior")
			}
		})
	}
}

// seedVotes writes one vote per shape the vote mode must handle and returns the indexed pages.
// Only v-ok is eligible: the others are soft-deleted, deleted (tombstoned mapping), never
// processed (no mapping), indexed without a record, or undecodable.
func (f *fixture) seedVotes(t *testing.T) [][]map[string]any {
	t.Helper()
	f.putPoll(t, "v-ok", map[string]any{"poll_id": "v-ok", "poll_type": "majority", "quorum_percentage": "50", "winning_threshold_percentage": "66"})
	f.mapVote(t, "v-ok", "1")
	f.putPoll(t, "v-deleted", map[string]any{"poll_id": "v-deleted", "poll_type": "majority", "_sdc_deleted_at": "2026"})
	f.mapVote(t, "v-deleted", "1")
	f.putPoll(t, "v-tomb", map[string]any{"poll_id": "v-tomb", "poll_type": "majority"})
	f.mapVote(t, "v-tomb", "!del")
	f.putPoll(t, "v-unmapped", map[string]any{"poll_id": "v-unmapped", "poll_type": "majority"})
	_, err := f.objectsKV.Put(context.Background(), "itx-poll.v-bad", []byte{0xc1}) // neither JSON nor msgpack
	require.NoError(t, err)
	f.mapVote(t, "v-bad", "1")

	return [][]map[string]any{
		{osVoteHit("v-ok"), osVoteHit("v-deleted"), osVoteHit("v-tomb")},
		{osVoteHit("v-unmapped"), osVoteHit("v-missing"), osVoteHit("v-bad"), osVoteHit("v-ok"), osVoteHit("")},
	}
}

// Votes mode replays an indexed vote's itx-poll record with its own bytes, so the live vote
// handler re-indexes it as an update. It never revives a deleted vote or creates a new one.
func TestReindex_VotesReplaysMappedVotesWithTheirOwnBytes(t *testing.T) {
	f := newFixture(t)
	pages := f.seedVotes(t)
	before, err := f.objectsKV.Get(context.Background(), "itx-poll.v-ok")
	require.NoError(t, err)
	untouched := map[string]uint64{}
	for _, id := range []string{"v-deleted", "v-tomb", "v-unmapped", "v-bad"} {
		untouched[id] = f.revision(t, "itx-poll."+id)
	}
	stub := newOpenSearchStub(t, -1, nil, pages...)

	var seen []string
	var mu sync.Mutex
	sub, err := f.conn.Subscribe("$KV.v1-objects.itx-poll.>", func(m *nats.Msg) {
		mu.Lock()
		seen = append(seen, m.Subject)
		mu.Unlock()
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	require.NoError(t, f.conn.Flush())

	var keys []string
	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Votes: true, Apply: true, RatePerSecond: 1000, OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)
	time.Sleep(200 * time.Millisecond)

	assert.Equal(t, []string{"itx-poll.v-ok"}, keys)
	assert.Equal(t, 8, res.Scanned)
	assert.Equal(t, 1, res.Duplicates)
	assert.Equal(t, 1, res.SkippedNoID)
	assert.Equal(t, 1, res.SkippedDeleted)
	assert.Equal(t, 1, res.SkippedTomb)
	assert.Equal(t, 1, res.SkippedNoMap)
	assert.Equal(t, 1, res.NotFound)
	assert.Equal(t, 1, res.Undecodable)
	assert.Equal(t, 1, res.Eligible)
	assert.Equal(t, 1, res.Replayed)
	assert.Zero(t, res.Conflicts)
	assert.Zero(t, res.Failed)

	after, err := f.objectsKV.Get(context.Background(), "itx-poll.v-ok")
	require.NoError(t, err)
	assert.Greater(t, after.Revision(), before.Revision(), "a new revision triggers the consumer")
	assert.Equal(t, before.Value(), after.Value(), "bytes must be unchanged")
	for id, rev := range untouched {
		assert.Equal(t, rev, f.revision(t, "itx-poll."+id), "%s is not eligible and must be untouched", id)
	}

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"$KV.v1-objects.itx-poll.v-ok"}, seen)
}

// Vote replay must accept only records the live PollDBRaw decoder can process.
func TestReindex_VotesValidatesRecordsBeforeReplay(t *testing.T) {
	for encoding, marshal := range map[string]func(any) ([]byte, error){
		"json": json.Marshal, "msgpack": msgpack.Marshal,
	} {
		for _, apply := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/apply=%t", encoding, apply), func(t *testing.T) {
				f := newFixture(t)
				records := []map[string]any{
					{"num_winners": "bad"},
					{"num_response_received": "bad"},
					{"total_voting_request_invitations": "bad"},
					{"name": []string{"invalid"}},
					// Optional malformed rules remain tolerated by the live handler.
					{"num_winners": "1", "quorum_percentage": "bad", "winning_threshold_percentage": "bad"},
				}
				var hits []map[string]any
				var before []jetstream.KeyValueEntry
				for i, rec := range records {
					id := fmt.Sprintf("v-%d", i)
					rec["poll_id"], rec["poll_type"] = id, "majority"
					value, err := marshal(rec)
					require.NoError(t, err)
					_, err = f.objectsKV.Put(context.Background(), "itx-poll."+id, value)
					require.NoError(t, err)
					f.mapVote(t, id, "1")
					entry, err := f.objectsKV.Get(context.Background(), "itx-poll."+id)
					require.NoError(t, err)
					before = append(before, entry)
					hits = append(hits, osVoteHit(id))
				}
				stub := newOpenSearchStub(t, -1, nil, hits)
				var keys []string
				res, err := reindex(context.Background(), f.js,
					options{OpenSearchURL: stub.URL, Votes: true, PollType: "majority", Apply: apply, RatePerSecond: 1000, OnEligible: collect(&keys)}, slog.Default())
				require.NoError(t, err)
				assert.Equal(t, []string{"itx-poll.v-4"}, keys)
				assert.Equal(t, len(records), res.Scanned)
				assert.Equal(t, 4, res.Undecodable)
				assert.Equal(t, 1, res.Eligible)
				assert.Zero(t, res.Failed)
				assert.Zero(t, res.Conflicts)
				if apply {
					assert.Equal(t, 1, res.Replayed)
				} else {
					assert.Zero(t, res.Replayed)
				}
				for i, entry := range before {
					after, err := f.objectsKV.Get(context.Background(), entry.Key())
					require.NoError(t, err)
					assert.Equal(t, entry.Value(), after.Value(), "original bytes must be preserved")
					if apply && i == 4 {
						assert.Greater(t, after.Revision(), entry.Revision())
					} else {
						assert.Equal(t, entry.Revision(), after.Revision(), "skipped or dry-run records must be untouched")
					}
				}
			})
		}
	}
}

// -poll-type matches the record's poll_type, which is what the handler will index.
func TestReindex_VotesPollTypeFilter(t *testing.T) {
	f := newFixture(t)
	f.putPoll(t, "v-majority", map[string]any{"poll_id": "v-majority", "poll_type": "majority", "quorum_percentage": 50})
	f.putPoll(t, "v-generic", map[string]any{"poll_id": "v-generic", "poll_type": "generic"})
	f.putPoll(t, "v-notype", map[string]any{"poll_id": "v-notype"})
	for _, id := range []string{"v-majority", "v-generic", "v-notype"} {
		f.mapVote(t, id, "1")
	}
	stub := newOpenSearchStub(t, -1, nil, []map[string]any{osVoteHit("v-majority"), osVoteHit("v-generic"), osVoteHit("v-notype")})

	var keys []string
	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Votes: true, PollType: "majority", OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, []string{"itx-poll.v-majority"}, keys)
	assert.Equal(t, 2, res.SkippedPollType)
	assert.Equal(t, 1, res.Eligible)
}

func TestReindex_VotesVoteUIDFilter(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"v-1", "v-2"} {
		f.putPoll(t, id, map[string]any{"poll_id": id, "poll_type": "majority"})
		f.mapVote(t, id, "1")
	}
	stub := newOpenSearchStub(t, -1, nil, []map[string]any{osVoteHit("v-1"), osVoteHit("v-2")})

	var keys []string
	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Votes: true, VoteUID: "v-2", OnEligible: collect(&keys)}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, []string{"itx-poll.v-2"}, keys)
	assert.Equal(t, 1, res.SkippedOther)
	assert.Equal(t, 1, res.Eligible)
}

func TestReindex_ScrollsTheModeObjectType(t *testing.T) {
	for name, tc := range map[string]struct {
		votes bool
		want  string
	}{
		"default": {want: "vote_response"},
		"votes":   {votes: true, want: "vote"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			stub := newOpenSearchStub(t, -1, nil)

			_, err := reindex(context.Background(), f.js, options{OpenSearchURL: stub.URL, Votes: tc.votes}, slog.Default())
			require.NoError(t, err)

			bodies := stub.searchBodies()
			require.Len(t, bodies, 1)
			var body struct {
				Query struct {
					Term map[string]string `json:"term"`
				} `json:"query"`
			}
			require.NoError(t, json.Unmarshal([]byte(bodies[0]), &body))
			assert.Equal(t, map[string]string{"object_type": tc.want}, body.Query.Term)
		})
	}
}

func TestReindex_VotesRejectsResponseOnlyFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		opts options
		want string
	}{
		"pseudo-anonymous-only":    {opts: options{Votes: true, PseudoAnonymousOnly: true}, want: "-pseudo-anonymous-only"},
		"skip-reindexed":           {opts: options{Votes: true, SkipReindexed: true}, want: "-skip-reindexed"},
		"poll-type without -votes": {opts: options{PollType: "majority"}, want: "-poll-type requires -votes"},
	} {
		t.Run(name, func(t *testing.T) {
			stub := newOpenSearchStub(t, -1, nil)
			tc.opts.OpenSearchURL = stub.URL

			res, err := reindex(context.Background(), nil, tc.opts, slog.Default())
			require.ErrorContains(t, err, tc.want)
			assert.Nil(t, res)
			assert.Empty(t, stub.searchBodies(), "an invalid combination is rejected before any search")
		})
	}
}

// A vote record that changes between the read and the re-put is not overwritten: the newer
// upstream write already went through the consumer.
func TestReindex_VotesCountsAConflict(t *testing.T) {
	f := newFixture(t)
	f.putPoll(t, "v-1", map[string]any{"poll_id": "v-1", "poll_type": "majority", "quorum_percentage": 50})
	f.mapVote(t, "v-1", "1")
	stub := newOpenSearchStub(t, -1, nil, []map[string]any{osVoteHit("v-1")})

	newer := []byte(`{"poll_id":"v-1","poll_type":"majority","quorum_percentage":60}`)
	changeUpstream := func(key string) {
		_, err := f.objectsKV.Put(context.Background(), key, newer)
		require.NoError(t, err)
	}

	res, err := reindex(context.Background(), f.js,
		options{OpenSearchURL: stub.URL, Votes: true, Apply: true, RatePerSecond: 1000, OnEligible: changeUpstream}, slog.Default())
	require.NoError(t, err)

	assert.Equal(t, 1, res.Conflicts)
	assert.Zero(t, res.Replayed)
	assert.Zero(t, res.Failed)
	current, err := f.objectsKV.Get(context.Background(), "itx-poll.v-1")
	require.NoError(t, err)
	assert.Equal(t, newer, current.Value(), "the newer upstream write must survive")
}

func TestReindex_VotesAPersistentReadErrorAbortsTheRun(t *testing.T) {
	for name, failKey := range map[string]string{"record": "itx-poll.v-1", "mapping": "vote.v-1"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.putPoll(t, "v-1", map[string]any{"poll_id": "v-1"})
			f.mapVote(t, "v-1", "1")

			res := &result{}
			r := &runner{
				objectsKV:  failingKV{KeyValue: f.objectsKV, failKey: failKey},
				mappingsKV: failingKV{KeyValue: f.mappingsKV, failKey: failKey},
				opts:       options{Votes: true},
				res:        res,
				logger:     slog.Default(),
				seen:       map[string]bool{},
			}

			err := r.process(context.Background(), openSearchHit{Source: openSearchSource{ObjectID: "v-1"}})

			require.Error(t, err)
			assert.Contains(t, err.Error(), "after 4 attempts")
			assert.Zero(t, res.NotFound)
			assert.Zero(t, res.SkippedNoMap)
			assert.Zero(t, res.Eligible)
		})
	}
}

// pgStateDSN returns a DSN whose search_path is a fresh schema, dropped after the test.
func pgStateDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("VOTING_STATE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set VOTING_STATE_TEST_DATABASE_URL to a disposable local Postgres database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	name := fmt.Sprintf("voting_reindex_test_%d", time.Now().UnixNano())
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec(ctx, "DROP SCHEMA "+name+" CASCADE")
		assert.NoError(t, err)
		admin.Close()
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestReindexPostgres_RequiresVerifiedCheckpoint(t *testing.T) {
	dsn := pgStateDSN(t)
	t.Setenv("VOTING_STATE_DATABASE_URL", dsn)
	ctx := context.Background()
	f := newFixture(t)
	want := f.seedRecords(t)
	before := f.revision(t, want[0])
	stub := newOpenSearchStub(t, -1, nil, indexedPages()...)
	opts := options{OpenSearchURL: stub.URL, Apply: true, RatePerSecond: 1000}

	state, err := eventstate.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(state.Close)

	t.Run("an unverified database is refused and nothing is replayed", func(t *testing.T) {
		require.NoError(t, state.ApplySchema(ctx))
		_, err := reindexPostgres(ctx, f.js, opts, slog.Default())
		require.Error(t, err)
		assert.Equal(t, before, f.revision(t, want[0]), "no record is re-put without a checkpoint")
		assert.Empty(t, stub.searchBodies(), "the index is not even queried")
	})

	t.Run("a verified checkpoint replays from Postgres state without the legacy bucket", func(t *testing.T) {
		// Write the state and checkpoint directly: Import takes a database-wide
		// advisory lock, which would make this test collide with the eventstate
		// package's import tests when packages run in parallel against one database.
		for kind, ids := range map[domain.MappingKind][]string{
			domain.MappingKindVote:         {"vote-1"},
			domain.MappingKindVoteResponse: {"r1", "r2", "r4", "r6", "r7"},
		} {
			for _, id := range ids {
				require.NoError(t, state.MarkSynced(ctx, kind, id))
			}
		}
		require.NoError(t, state.MarkTombstoned(ctx, domain.MappingKindVote, "vote-gone"))
		require.NoError(t, state.MarkTombstoned(ctx, domain.MappingKindVoteResponse, "r5"))
		admin, err := pgxpool.New(ctx, dsn)
		require.NoError(t, err)
		t.Cleanup(admin.Close)
		_, err = admin.Exec(ctx, "INSERT INTO voting_state_cutover(singleton,source_last_sequence) VALUES(true,1)")
		require.NoError(t, err)
		require.NoError(t, f.js.DeleteKeyValue(ctx, "v1-mappings"))

		res, err := reindexPostgres(ctx, f.js, opts, slog.Default())
		require.NoError(t, err)
		assert.Equal(t, 2, res.Replayed)
		assert.Greater(t, f.revision(t, want[0]), before)
	})
}
