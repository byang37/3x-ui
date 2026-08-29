package mieru

import (
	"net"
	"reflect"
	"testing"
	"time"
)

func TestTrafficStoreCollectsDeltasAndOnlineUsers(t *testing.T) {
	store := NewTrafficStore()
	left, right := net.Pipe()
	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})
	session := store.Begin(7, "cm-entry", "alice", left)
	session.AddUpload(6)
	session.AddDownload(8)

	deltas, online := store.Collect()
	wantDeltas := []TrafficDelta{{InboundID: 7, Tag: "cm-entry", Email: "alice", Up: 6, Down: 8}}
	if !reflect.DeepEqual(deltas, wantDeltas) {
		t.Fatalf("deltas = %#v, want %#v", deltas, wantDeltas)
	}
	if !reflect.DeepEqual(online, []string{"alice"}) {
		t.Fatalf("online = %#v, want alice", online)
	}

	deltas, online = store.Collect()
	if len(deltas) != 0 || !reflect.DeepEqual(online, []string{"alice"}) {
		t.Fatalf("second collect = %#v, %#v", deltas, online)
	}
	session.Close()
	_, online = store.Collect()
	if len(online) != 0 {
		t.Fatalf("online after close = %#v", online)
	}
}

func TestSessionCounterCollectsDistinctDestinations(t *testing.T) {
	store := NewTrafficStore()
	left, right := net.Pipe()
	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})
	session := store.Begin(7, "cm-entry", "alice", left)
	t.Cleanup(session.Close)
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)

	session.ObserveDestination("example.com", DestinationTypeDomain, now)
	session.ObserveDestination("example.com", DestinationTypeDomain, now.Add(time.Second))
	session.ObserveDestination("1.2.3.4", DestinationTypeIP, now.Add(2*time.Second))

	want := []DestinationObservation{
		{At: now, InboundID: 7, Tag: "cm-entry", Email: "alice", Target: "example.com", TargetType: DestinationTypeDomain},
		{At: now.Add(2 * time.Second), InboundID: 7, Tag: "cm-entry", Email: "alice", Target: "1.2.3.4", TargetType: DestinationTypeIP},
	}
	if got := store.CollectDestinations(); !reflect.DeepEqual(got, want) {
		t.Fatalf("destinations = %#v, want %#v", got, want)
	}
	if got := store.CollectDestinations(); len(got) != 0 {
		t.Fatalf("second destination collect = %#v, want empty", got)
	}
}

func TestTrafficStoreScopedResetDoesNotReturnOldBytes(t *testing.T) {
	store := NewTrafficStore()
	a := store.Begin(7, "first", "alice", nil)
	b := store.Begin(7, "first", "bob", nil)
	c := store.Begin(8, "second", "alice", nil)
	t.Cleanup(func() {
		a.Close()
		b.Close()
		c.Close()
	})
	a.AddUpload(10)
	b.AddUpload(20)
	c.AddUpload(30)

	store.ResetClient(7, "alice")
	a.AddUpload(1)
	deltas, _ := store.Collect()
	want := []TrafficDelta{
		{InboundID: 7, Tag: "first", Email: "alice", Up: 1},
		{InboundID: 7, Tag: "first", Email: "bob", Up: 20},
		{InboundID: 8, Tag: "second", Email: "alice", Up: 30},
	}
	if !reflect.DeepEqual(deltas, want) {
		t.Fatalf("after client reset = %#v, want %#v", deltas, want)
	}

	a.AddDownload(11)
	b.AddDownload(21)
	c.AddDownload(31)
	store.ResetInbound(7)
	deltas, _ = store.Collect()
	want = []TrafficDelta{{InboundID: 8, Tag: "second", Email: "alice", Down: 31}}
	if !reflect.DeepEqual(deltas, want) {
		t.Fatalf("after inbound reset = %#v, want %#v", deltas, want)
	}

	c.AddUpload(40)
	store.ResetAll()
	deltas, _ = store.Collect()
	if len(deltas) != 0 {
		t.Fatalf("after all reset = %#v", deltas)
	}
}
