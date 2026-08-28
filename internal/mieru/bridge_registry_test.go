package mieru

import (
	"sync"
	"testing"
)

func TestBridgeForIsStableAndLoopbackOnly(t *testing.T) {
	const inboundID = 9001
	ReleaseBridge(inboundID)
	t.Cleanup(func() { ReleaseBridge(inboundID) })

	first, err := BridgeFor(inboundID)
	if err != nil {
		t.Fatalf("BridgeFor first call: %v", err)
	}
	second, err := BridgeFor(inboundID)
	if err != nil {
		t.Fatalf("BridgeFor second call: %v", err)
	}
	if first != second {
		t.Fatalf("endpoint changed from %+v to %+v", first, second)
	}
	if first.Host != "127.0.0.1" || first.Port < 1 || first.Port > 65535 {
		t.Fatalf("endpoint = %+v, want loopback and a valid port", first)
	}
}

func TestBridgeForConcurrentCallsReturnOneEndpoint(t *testing.T) {
	const inboundID = 9002
	ReleaseBridge(inboundID)
	t.Cleanup(func() { ReleaseBridge(inboundID) })

	const callers = 16
	results := make(chan BridgeEndpoint, callers)
	errors := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			endpoint, err := BridgeFor(inboundID)
			results <- endpoint
			errors <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errors)

	for err := range errors {
		if err != nil {
			t.Fatalf("BridgeFor: %v", err)
		}
	}
	var want BridgeEndpoint
	for endpoint := range results {
		if want == (BridgeEndpoint{}) {
			want = endpoint
		}
		if endpoint != want {
			t.Fatalf("endpoint = %+v, want %+v", endpoint, want)
		}
	}
}
