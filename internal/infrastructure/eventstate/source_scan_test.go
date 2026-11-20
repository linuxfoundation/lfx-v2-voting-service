// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventstate

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
)

func testKV(t *testing.T) (jetstream.JetStream, jetstream.KeyValue, string) {
	t.Helper()
	srv, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true})
	require.NoError(t, err)
	go srv.Start()
	require.True(t, srv.ReadyForConnections(5*time.Second))
	t.Cleanup(func() { srv.Shutdown(); srv.WaitForShutdown() })
	nc, err := nats.Connect(srv.ClientURL(), nats.Timeout(5*time.Second))
	require.NoError(t, err)
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	bucket := "scan-test"
	kv, err := js.CreateKeyValue(context.Background(), jetstream.KeyValueConfig{Bucket: bucket, History: 5})
	require.NoError(t, err)
	return js, kv, bucket
}

func collect(t *testing.T, js jetstream.JetStream, bucket, filter string) map[string]scanEntry {
	t.Helper()
	stream, err := js.Stream(context.Background(), "KV_"+bucket)
	require.NoError(t, err)
	got := map[string]scanEntry{}
	require.NoError(t, natsStateSource{stream: stream}.LastPerSubject(context.Background(), "$KV."+bucket+"."+filter, func(e scanEntry) error {
		_, dup := got[e.Subject]
		require.False(t, dup, "a subject must be delivered once: %s", e.Subject)
		got[e.Subject] = e
		return nil
	}))
	return got
}

func TestNatsStateSourceLastPerSubject(t *testing.T) {
	js, kv, bucket := testKV(t)
	ctx := context.Background()
	for _, kvp := range [][2]string{
		{"vote.a", "old"}, {"vote.a", "1"}, // latest value wins
		{"vote.b", "1"},
		{"vote.gone", "1"},
		{"vote.purged", "1"},
		{"vote.recreated", "1"},
		{"other.ignored", "1"},
	} {
		_, err := kv.Put(ctx, kvp[0], []byte(kvp[1]))
		require.NoError(t, err)
	}
	require.NoError(t, kv.Delete(ctx, "vote.gone"))
	require.NoError(t, kv.Purge(ctx, "vote.purged"))
	require.NoError(t, kv.Delete(ctx, "vote.recreated"))
	_, err := kv.Put(ctx, "vote.recreated", []byte("again"))
	require.NoError(t, err)

	got := collect(t, js, bucket, "vote.>")
	data := map[string]string{}
	for subject, e := range got {
		data[subject[len("$KV."+bucket+"."):]] = string(e.Data)
		if subject == "$KV."+bucket+".vote.gone" || subject == "$KV."+bucket+".vote.purged" {
			require.True(t, isDeleteMessage(e.Header), "deletes arrive as markers: %s", subject)
		}
	}
	require.Equal(t, "1", data["vote.a"])
	require.Equal(t, "1", data["vote.b"])
	require.Equal(t, "again", data["vote.recreated"])
	require.NotContains(t, data, "other.ignored")
	require.Len(t, got, 5)

	t.Run("no match is not an error and the consumer is cleaned up", func(t *testing.T) {
		require.Empty(t, collect(t, js, bucket, "nothing.>"))
		stream, err := js.Stream(ctx, "KV_"+bucket)
		require.NoError(t, err)
		n := 0
		it := stream.ListConsumers(ctx)
		for range it.Info() {
			n++
		}
		require.Equal(t, 0, n, "scan consumers must not linger")
	})
}

func TestNatsStateSourceBatches(t *testing.T) {
	js, kv, bucket := testKV(t)
	ctx := context.Background()
	const keys = 2500 // more than two fetch batches
	for i := 0; i < keys; i++ {
		_, err := kv.Put(ctx, fmt.Sprintf("vote_response.k%05d", i), []byte("old"))
		require.NoError(t, err)
	}
	for i := 0; i < keys; i += 2 {
		_, err := kv.Put(ctx, fmt.Sprintf("vote_response.k%05d", i), []byte("1"))
		require.NoError(t, err)
	}
	got := collect(t, js, bucket, "vote_response.>")
	require.Len(t, got, keys)
	for i := 0; i < keys; i++ {
		want := "old"
		if i%2 == 0 {
			want = "1"
		}
		require.Equal(t, want, string(got[fmt.Sprintf("$KV.%s.vote_response.k%05d", bucket, i)].Data))
	}
}

func TestIsDeleteMessage(t *testing.T) {
	require.True(t, isDeleteMessage(nats.Header{"KV-Operation": []string{"DEL"}}))
	require.True(t, isDeleteMessage(nats.Header{"KV-Operation": []string{"PURGE"}}))
	require.True(t, isDeleteMessage(nats.Header{jetstream.MarkerReasonHeader: []string{"MaxAge"}}))
	require.False(t, isDeleteMessage(nil))
	require.False(t, isDeleteMessage(nats.Header{"KV-Operation": []string{"PUT"}}))
}

type fakeMsg struct {
	jetstream.Msg
	subject string
	data    []byte
	seq     uint64
	pending uint64
}

func (m fakeMsg) Subject() string      { return m.subject }
func (m fakeMsg) Data() []byte         { return m.data }
func (m fakeMsg) Headers() nats.Header { return nil }
func (m fakeMsg) Metadata() (*jetstream.MsgMetadata, error) {
	return &jetstream.MsgMetadata{Sequence: jetstream.SequencePair{Stream: m.seq}, NumPending: m.pending}, nil
}

type fakeBatch struct{ msgs []jetstream.Msg }

func (b fakeBatch) Messages() <-chan jetstream.Msg {
	ch := make(chan jetstream.Msg, len(b.msgs))
	for _, m := range b.msgs {
		ch <- m
	}
	close(ch)
	return ch
}
func (b fakeBatch) Error() error { return nil }

// fakeConsumer announces `announced` entries and hands out the scripted batches.
type fakeConsumer struct {
	announced uint64
	batches   [][]jetstream.Msg
	fetches   int
}

func (c *fakeConsumer) CachedInfo() *jetstream.ConsumerInfo {
	return &jetstream.ConsumerInfo{NumPending: c.announced}
}
func (c *fakeConsumer) Fetch(int, ...jetstream.FetchOpt) (jetstream.MessageBatch, error) {
	c.fetches++
	if len(c.batches) == 0 {
		return fakeBatch{}, nil
	}
	b := c.batches[0]
	c.batches = c.batches[1:]
	return fakeBatch{msgs: b}, nil
}

func entries(n int, skip ...int) []jetstream.Msg {
	skipped := map[int]bool{}
	for _, s := range skip {
		skipped[s] = true
	}
	var out []jetstream.Msg
	for i := 1; i <= n; i++ {
		if skipped[i] {
			continue
		}
		out = append(out, fakeMsg{subject: fmt.Sprintf("k%d", i), seq: uint64(i), pending: uint64(n - i)})
	}
	return out
}

func TestDrainConsumerRequiresEveryAnnouncedEntry(t *testing.T) {
	run := func(c *fakeConsumer) (int, error) {
		n := 0
		err := drainConsumer(context.Background(), c, func(scanEntry) error { n++; return nil })
		return n, err
	}
	t.Run("complete across batches", func(t *testing.T) {
		all := entries(5)
		n, err := run(&fakeConsumer{announced: 5, batches: [][]jetstream.Msg{all[:2], all[2:]}})
		require.NoError(t, err)
		require.Equal(t, 5, n)
	})
	t.Run("nothing announced is complete", func(t *testing.T) {
		n, err := run(&fakeConsumer{})
		require.NoError(t, err)
		require.Zero(t, n)
	})
	t.Run("a lost middle entry is detected, not certified", func(t *testing.T) {
		_, err := run(&fakeConsumer{announced: 3, batches: [][]jetstream.Msg{entries(3, 2)}})
		require.ErrorIs(t, err, ErrScanIncomplete)
		require.Equal(t, "scan_incomplete", MigrationFailureCategory(err))
	})
	t.Run("a lost final entry stalls and is not certified", func(t *testing.T) {
		c := &fakeConsumer{announced: 3, batches: [][]jetstream.Msg{entries(3)[:2]}}
		_, err := run(c)
		require.ErrorIs(t, err, ErrScanStalled)
		require.Equal(t, "scan_incomplete", MigrationFailureCategory(err))
		require.Equal(t, 1+scanMaxIdle, c.fetches)
	})
	t.Run("a lost first entry is detected", func(t *testing.T) {
		_, err := run(&fakeConsumer{announced: 3, batches: [][]jetstream.Msg{entries(3, 1)}})
		require.ErrorIs(t, err, ErrScanIncomplete)
	})
	t.Run("more entries than announced is not accepted", func(t *testing.T) {
		_, err := run(&fakeConsumer{announced: 2, batches: [][]jetstream.Msg{entries(3)}})
		require.ErrorIs(t, err, ErrScanIncomplete)
	})
}
