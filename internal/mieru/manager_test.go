package mieru

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

var errFakeServerStopped = errors.New("fake Mieru server stopped")

type fakeRuntimeServer struct {
	stop      chan struct{}
	stopOnce  sync.Once
	startMu   sync.Mutex
	started   int
	stopped   int
	acceptErr error
	startErr  error
}

func newFakeRuntimeServer() *fakeRuntimeServer {
	return &fakeRuntimeServer{stop: make(chan struct{}), acceptErr: errFakeServerStopped}
}

func (s *fakeRuntimeServer) Start() error {
	s.startMu.Lock()
	s.started++
	s.startMu.Unlock()
	return s.startErr
}

func (s *fakeRuntimeServer) Accept() (acceptedConnection, error) {
	<-s.stop
	return acceptedConnection{}, s.acceptErr
}

func (s *fakeRuntimeServer) Stop() error {
	s.stopOnce.Do(func() {
		s.startMu.Lock()
		s.stopped++
		s.startMu.Unlock()
		close(s.stop)
	})
	return nil
}

func (s *fakeRuntimeServer) counts() (int, int) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	return s.started, s.stopped
}

type blockingStopRuntimeServer struct {
	*fakeRuntimeServer
	stopEntered chan struct{}
	releaseStop chan struct{}
	stopOnce    sync.Once
}

func newBlockingStopRuntimeServer() *blockingStopRuntimeServer {
	return &blockingStopRuntimeServer{
		fakeRuntimeServer: newFakeRuntimeServer(),
		stopEntered:       make(chan struct{}),
		releaseStop:       make(chan struct{}),
	}
}

func (s *blockingStopRuntimeServer) Stop() error {
	s.stopOnce.Do(func() {
		close(s.stopEntered)
		<-s.releaseStop
		_ = s.fakeRuntimeServer.Stop()
	})
	return nil
}

func TestManagerKeepsMultipleUnchangedInstances(t *testing.T) {
	var createdMu sync.Mutex
	created := make(map[int][]*fakeRuntimeServer)
	factory := func(config InstanceConfig) (runtimeServer, error) {
		server := newFakeRuntimeServer()
		createdMu.Lock()
		created[config.ID] = append(created[config.ID], server)
		createdMu.Unlock()
		return server, nil
	}
	manager := newManagerWithFactory(factory)
	t.Cleanup(manager.StopAll)
	first := managerTestConfig(9201, "first", []User{{Name: "alice", Password: "secret-a"}})
	second := managerTestConfig(9202, "second", []User{{Name: "bob", Password: "secret-b"}})

	if err := manager.Ensure(first); err != nil {
		t.Fatalf("Ensure first: %v", err)
	}
	if err := manager.Ensure(second); err != nil {
		t.Fatalf("Ensure second: %v", err)
	}
	if err := manager.Ensure(first); err != nil {
		t.Fatalf("Ensure unchanged first: %v", err)
	}
	createdMu.Lock()
	firstCreated, secondCreated := len(created[first.ID]), len(created[second.ID])
	createdMu.Unlock()
	if firstCreated != 1 || secondCreated != 1 {
		t.Fatalf("created servers = first:%d second:%d", firstCreated, secondCreated)
	}
	if manager.Len() != 2 {
		t.Fatalf("manager length = %d, want 2", manager.Len())
	}
}

func TestManagerChangedPasswordReplacesServerAndClosesUserSessions(t *testing.T) {
	var createdMu sync.Mutex
	var created []*fakeRuntimeServer
	factory := func(InstanceConfig) (runtimeServer, error) {
		server := newFakeRuntimeServer()
		createdMu.Lock()
		created = append(created, server)
		createdMu.Unlock()
		return server, nil
	}
	manager := newManagerWithFactory(factory)
	t.Cleanup(manager.StopAll)
	before := managerTestConfig(9203, "entry", []User{{Name: "alice", Password: "old-secret"}})
	if err := manager.Ensure(before); err != nil {
		t.Fatalf("Ensure before: %v", err)
	}
	left, right := net.Pipe()
	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})
	session := manager.traffic.Begin(before.ID, before.Tag, "alice", left)
	t.Cleanup(session.Close)

	after := before
	after.Users = []User{{Name: "alice", Password: "new-secret"}}
	if err := manager.Ensure(after); err != nil {
		t.Fatalf("Ensure after: %v", err)
	}
	createdMu.Lock()
	servers := append([]*fakeRuntimeServer(nil), created...)
	createdMu.Unlock()
	if len(servers) != 2 {
		t.Fatalf("created %d servers, want 2", len(servers))
	}
	_, stopped := servers[0].counts()
	if stopped != 1 {
		t.Fatalf("old server stopped %d times, want 1", stopped)
	}
	_ = right.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := right.Read(make([]byte, 1)); err == nil {
		t.Fatal("password change left the old user connection open")
	}
}

func TestManagerRetriesIdenticalReplacementAfterStartFailure(t *testing.T) {
	var created []*fakeRuntimeServer
	manager := newManagerWithFactory(func(InstanceConfig) (runtimeServer, error) {
		server := newFakeRuntimeServer()
		if len(created) == 1 {
			server.startErr = errors.New("replacement start failed")
		}
		created = append(created, server)
		return server, nil
	})
	t.Cleanup(manager.StopAll)

	before := managerTestConfig(9223, "retry-replacement", []User{{Name: "alice", Password: "old"}})
	if err := manager.Ensure(before); err != nil {
		t.Fatalf("Ensure initial instance: %v", err)
	}
	after := before
	after.Users = []User{{Name: "alice", Password: "new"}}
	if err := manager.Ensure(after); err == nil {
		t.Fatal("replacement start unexpectedly succeeded")
	}
	if err := manager.Ensure(after); err != nil {
		t.Fatalf("retry identical replacement: %v", err)
	}
	if len(created) != 3 {
		t.Fatalf("created %d servers, want 3", len(created))
	}
	manager.mu.Lock()
	current := manager.instances[after.ID]
	manager.mu.Unlock()
	if current == nil || current.server != created[2] {
		t.Fatal("retry did not install the successfully started replacement")
	}
}

func TestManagerReconcileRemovesMissingInbound(t *testing.T) {
	servers := make(map[int]*fakeRuntimeServer)
	manager := newManagerWithFactory(func(config InstanceConfig) (runtimeServer, error) {
		server := newFakeRuntimeServer()
		servers[config.ID] = server
		return server, nil
	})
	t.Cleanup(manager.StopAll)
	first := managerTestConfig(9204, "first", []User{{Name: "alice", Password: "secret-a"}})
	second := managerTestConfig(9205, "second", []User{{Name: "bob", Password: "secret-b"}})
	if err := manager.Reconcile([]InstanceConfig{first, second}); err != nil {
		t.Fatalf("initial Reconcile: %v", err)
	}
	if err := manager.Reconcile([]InstanceConfig{first}); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}
	if manager.Len() != 1 {
		t.Fatalf("manager length = %d, want 1", manager.Len())
	}
	_, stopped := servers[second.ID].counts()
	if stopped != 1 {
		t.Fatalf("removed server stopped %d times, want 1", stopped)
	}
}

func TestManagerReconcileDoesNotRemoveConcurrentEnsure(t *testing.T) {
	factoryEntered := make(chan struct{})
	releaseFactory := make(chan struct{})
	var factoryCalls int
	manager := newManagerWithFactory(func(InstanceConfig) (runtimeServer, error) {
		factoryCalls++
		if factoryCalls == 2 {
			close(factoryEntered)
			<-releaseFactory
		}
		return newFakeRuntimeServer(), nil
	})
	t.Cleanup(manager.StopAll)

	stale := managerTestConfig(9220, "stale-reconcile", []User{{Name: "alice", Password: "old"}})
	if err := manager.Ensure(stale); err != nil {
		t.Fatalf("Ensure initial instance: %v", err)
	}
	changed := stale
	changed.Users = []User{{Name: "alice", Password: "new"}}
	concurrent := managerTestConfig(9221, "concurrent-ensure", []User{{Name: "bob", Password: "secret"}})

	reconcileDone := make(chan error, 1)
	go func() { reconcileDone <- manager.Reconcile([]InstanceConfig{changed}) }()
	select {
	case <-factoryEntered:
	case <-time.After(time.Second):
		t.Fatal("Reconcile did not enter replacement factory")
	}

	ensureDone := make(chan error, 1)
	go func() { ensureDone <- manager.Ensure(concurrent) }()
	// Let the concurrent Ensure queue for the manager lock before Reconcile
	// advances from its per-item Ensure to the missing-instance scan.
	time.Sleep(20 * time.Millisecond)
	close(releaseFactory)

	select {
	case err := <-reconcileDone:
		if err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Reconcile did not complete")
	}
	select {
	case err := <-ensureDone:
		if err != nil {
			t.Fatalf("concurrent Ensure: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("concurrent Ensure did not complete")
	}

	manager.mu.Lock()
	current := manager.instances[concurrent.ID]
	manager.mu.Unlock()
	if current == nil {
		t.Fatal("stale Reconcile removed the concurrently ensured instance")
	}
}

func TestManagerRejectsReconcileSnapshotOlderThanInteractiveEnsure(t *testing.T) {
	manager := newManagerWithFactory(func(InstanceConfig) (runtimeServer, error) {
		return newFakeRuntimeServer(), nil
	})
	t.Cleanup(manager.StopAll)

	generation := manager.Generation()
	concurrent := managerTestConfig(9222, "newer-interactive-state", []User{{Name: "alice", Password: "secret"}})
	if err := manager.Ensure(concurrent); err != nil {
		t.Fatalf("Ensure newer state: %v", err)
	}
	if err := manager.ReconcileAt(nil, generation); !errors.Is(err, ErrStaleReconcile) {
		t.Fatalf("ReconcileAt stale generation error = %v, want %v", err, ErrStaleReconcile)
	}

	manager.mu.Lock()
	current := manager.instances[concurrent.ID]
	manager.mu.Unlock()
	if current == nil {
		t.Fatal("stale reconcile removed instance installed by newer interactive mutation")
	}
}

func TestManagerRemoveSerializesBridgeReleaseWithReconcile(t *testing.T) {
	var createdMu sync.Mutex
	var created []*fakeRuntimeServer
	blocking := newBlockingStopRuntimeServer()
	factory := func(InstanceConfig) (runtimeServer, error) {
		createdMu.Lock()
		defer createdMu.Unlock()
		if len(created) == 0 {
			created = append(created, blocking.fakeRuntimeServer)
			return blocking, nil
		}
		server := newFakeRuntimeServer()
		created = append(created, server)
		return server, nil
	}
	manager := newManagerWithFactory(factory)
	t.Cleanup(manager.StopAll)
	config := managerTestConfig(9207, "serialized-remove", []User{{Name: "alice", Password: "secret"}})
	if err := manager.Ensure(config); err != nil {
		t.Fatalf("Ensure initial instance: %v", err)
	}

	removeDone := make(chan struct{})
	go func() {
		manager.Remove(config.ID)
		close(removeDone)
	}()
	select {
	case <-blocking.stopEntered:
	case <-time.After(time.Second):
		t.Fatal("Remove did not enter server Stop")
	}

	reconcileDone := make(chan error, 1)
	go func() { reconcileDone <- manager.Reconcile([]InstanceConfig{config}) }()
	select {
	case err := <-reconcileDone:
		t.Fatalf("Reconcile completed before Remove released its bridge: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(blocking.releaseStop)
	select {
	case <-removeDone:
	case <-time.After(time.Second):
		t.Fatal("Remove did not complete")
	}
	select {
	case err := <-reconcileDone:
		if err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Reconcile did not complete")
	}

	endpoint, err := BridgeFor(config.ID)
	if err != nil {
		t.Fatalf("BridgeFor: %v", err)
	}
	manager.mu.Lock()
	current := manager.instances[config.ID]
	manager.mu.Unlock()
	if current == nil {
		t.Fatal("recreated instance missing")
	}
	if current.endpoint != endpoint {
		t.Fatalf("recreated endpoint = %+v, want %+v", current.endpoint, endpoint)
	}
	if manager.Len() != 1 {
		t.Fatalf("manager length = %d, want 1", manager.Len())
	}
	createdMu.Lock()
	createdCount := len(created)
	createdMu.Unlock()
	if createdCount != 2 {
		t.Fatalf("created %d servers, want 2", createdCount)
	}
}

func TestManagerEnsureRepairsBridgeEndpointDrift(t *testing.T) {
	var createdMu sync.Mutex
	var created []*fakeRuntimeServer
	manager := newManagerWithFactory(func(InstanceConfig) (runtimeServer, error) {
		server := newFakeRuntimeServer()
		createdMu.Lock()
		created = append(created, server)
		createdMu.Unlock()
		return server, nil
	})
	t.Cleanup(manager.StopAll)
	config := managerTestConfig(9208, "endpoint-drift", []User{{Name: "alice", Password: "secret"}})
	if err := manager.Ensure(config); err != nil {
		t.Fatalf("Ensure initial instance: %v", err)
	}
	manager.mu.Lock()
	initial := manager.instances[config.ID]
	manager.mu.Unlock()
	if initial == nil {
		t.Fatal("initial instance missing")
	}

	ReleaseBridge(config.ID)
	reservation, err := net.Listen("tcp4", net.JoinHostPort(initial.endpoint.Host, strconv.Itoa(initial.endpoint.Port)))
	if err != nil {
		t.Fatalf("reserve old bridge endpoint: %v", err)
	}
	t.Cleanup(func() { _ = reservation.Close() })
	wantEndpoint, err := BridgeFor(config.ID)
	if err != nil {
		t.Fatalf("BridgeFor new endpoint: %v", err)
	}
	if wantEndpoint == initial.endpoint {
		t.Fatalf("new endpoint = %+v, want a different endpoint from %+v", wantEndpoint, initial.endpoint)
	}

	if err := manager.Ensure(config); err != nil {
		t.Fatalf("Ensure after endpoint drift: %v", err)
	}
	manager.mu.Lock()
	current := manager.instances[config.ID]
	manager.mu.Unlock()
	if current == nil {
		t.Fatal("repaired instance missing")
	}
	if current.endpoint != wantEndpoint {
		t.Fatalf("instance endpoint = %+v, want %+v", current.endpoint, wantEndpoint)
	}
	createdMu.Lock()
	createdCount := len(created)
	createdMu.Unlock()
	if createdCount != 2 {
		t.Fatalf("created %d servers, want 2", createdCount)
	}
	_, stopped := initial.server.(*fakeRuntimeServer).counts()
	if stopped != 1 {
		t.Fatalf("initial server stopped %d times, want 1", stopped)
	}
}

func TestListenerAddressReplacesOnlyTheHost(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		address string
		want    string
	}{
		{name: "IPv4", host: "192.0.2.10", address: ":443", want: "192.0.2.10:443"},
		{name: "IPv6", host: "2001:db8::10", address: "[::]:8443", want: "[2001:db8::10]:8443"},
		{name: "empty host", host: "", address: ":9443", want: ":9443"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listenerAddress(tt.host, tt.address)
			if err != nil {
				t.Fatalf("listenerAddress: %v", err)
			}
			if got != tt.want {
				t.Fatalf("address = %q, want %q", got, tt.want)
			}
		})
	}
}

type queuedRuntimeServer struct {
	accepted chan acceptedConnection
	stop     chan struct{}
	once     sync.Once
}

func (s *queuedRuntimeServer) Start() error { return nil }

func (s *queuedRuntimeServer) Accept() (acceptedConnection, error) {
	select {
	case accepted := <-s.accepted:
		return accepted, nil
	case <-s.stop:
		return acceptedConnection{}, errFakeServerStopped
	}
}

func (s *queuedRuntimeServer) Stop() error {
	s.once.Do(func() { close(s.stop) })
	return nil
}

type diagnosticAcceptResult struct {
	accepted acceptedConnection
	err      error
}

type diagnosticRuntimeServer struct {
	results chan diagnosticAcceptResult
	stop    chan struct{}
	once    sync.Once
}

func newDiagnosticRuntimeServer() *diagnosticRuntimeServer {
	return &diagnosticRuntimeServer{
		results: make(chan diagnosticAcceptResult, 2),
		stop:    make(chan struct{}),
	}
}

func (s *diagnosticRuntimeServer) Start() error { return nil }

func (s *diagnosticRuntimeServer) Accept() (acceptedConnection, error) {
	var result diagnosticAcceptResult
	select {
	case result = <-s.results:
	case <-s.stop:
		result.err = net.ErrClosed
	}
	return result.accepted, result.err
}

func (s *diagnosticRuntimeServer) Stop() error {
	s.once.Do(func() { close(s.stop) })
	return nil
}

type shutdownErrorRuntimeServer struct {
	err         error
	accepted    chan struct{}
	stopEntered chan struct{}
	release     chan struct{}
	once        sync.Once
}

func newShutdownErrorRuntimeServer(err error) *shutdownErrorRuntimeServer {
	return &shutdownErrorRuntimeServer{
		err:         err,
		accepted:    make(chan struct{}),
		stopEntered: make(chan struct{}),
		release:     make(chan struct{}),
	}
}

func (s *shutdownErrorRuntimeServer) Start() error { return nil }

func (s *shutdownErrorRuntimeServer) Accept() (acceptedConnection, error) {
	close(s.accepted)
	<-s.release
	return acceptedConnection{}, s.err
}

func (s *shutdownErrorRuntimeServer) Stop() error {
	s.once.Do(func() {
		close(s.stopEntered)
		close(s.release)
	})
	return nil
}

func (s *shutdownErrorRuntimeServer) awaitAccept(t *testing.T) {
	t.Helper()
	select {
	case <-s.accepted:
	case <-time.After(time.Second):
		t.Fatal("runtime server Accept was not called")
	}
}

func (s *shutdownErrorRuntimeServer) awaitStop(t *testing.T) {
	t.Helper()
	select {
	case <-s.stopEntered:
	case <-time.After(time.Second):
		t.Fatal("runtime server Stop was not called")
	}
}

func TestInstanceLogsUnexpectedAcceptError(t *testing.T) {
	config := managerTestConfig(9210, "diagnostic-accept", []User{{Name: "alice", Password: "mieru-password-accept"}})
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 1080}
	server := newDiagnosticRuntimeServer()
	server.results <- diagnosticAcceptResult{err: errors.New("unexpected accept diagnostic failure")}
	inst, err := startInstance(config, endpoint, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	assertDiagnosticLog(t, "unexpected accept diagnostic failure", config, endpoint, "", config.Users[0].Password, BridgeCredentialFor(config.ID, config.Users[0]).Password)
}

func TestInstanceContinuesAcceptingAfterConnectionError(t *testing.T) {
	config := managerTestConfig(9219, "recoverable-accept", []User{{Name: "alice", Password: "secret"}})
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 1089}
	server := newDiagnosticRuntimeServer()
	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	server.results <- diagnosticAcceptResult{err: errors.New("malformed SOCKS request")}
	server.results <- diagnosticAcceptResult{accepted: acceptedConnection{Conn: proxySide, User: "unknown"}}

	inst, err := startInstance(config, endpoint, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	_ = clientSide.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := clientSide.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection after recoverable Accept error was not handled")
	} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		t.Fatal("accept loop stopped after a recoverable connection error")
	}
}

func TestInstanceLogsUnknownAcceptedUser(t *testing.T) {
	config := managerTestConfig(9211, "diagnostic-user", []User{{Name: "alice", Password: "mieru-password-user"}})
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 1081}
	server := newDiagnosticRuntimeServer()
	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	server.results <- diagnosticAcceptResult{accepted: acceptedConnection{Conn: proxySide, User: "unknown-user"}}
	inst, err := startInstance(config, endpoint, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	assertDiagnosticLog(t, "accepted unknown user", config, endpoint, "unknown-user", config.Users[0].Password, BridgeCredentialFor(config.ID, config.Users[0]).Password)
}

func TestInstanceLogsBridgeFailureWithoutCredentials(t *testing.T) {
	config := managerTestConfig(9212, "diagnostic-bridge", []User{{Name: "alice", Password: "mieru-password-bridge"}})
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 0}
	server := newDiagnosticRuntimeServer()
	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	server.results <- diagnosticAcceptResult{accepted: acceptedConnection{
		Conn:    proxySide,
		User:    "alice",
		Request: ProxyRequest{Command: socksConnect},
	}}
	logger.Warningf("unrelated Mieru bridge failure: dial xray SOCKS bridge")
	inst, err := startInstance(config, endpoint, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	assertDiagnosticLog(t, "dial xray SOCKS bridge", config, endpoint, "alice", config.Users[0].Password, BridgeCredentialFor(config.ID, config.Users[0]).Password)
}

func TestInstanceLogsAcceptShutdownErrorsBeforeStop(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "closed network connection", err: net.ErrClosed},
		{name: "end of file", err: io.EOF},
		{name: "closed pipe", err: io.ErrClosedPipe},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := managerTestConfig(9213, "unexpected-accept-shutdown", nil)
			endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 1083}
			server := newDiagnosticRuntimeServer()
			marker := fmt.Sprintf("unexpected Mieru accept shutdown %s", test.name)
			server.results <- diagnosticAcceptResult{err: fmt.Errorf("%s: %w", marker, test.err)}
			inst, err := startInstance(config, endpoint, server, NewTrafficStore())
			if err != nil {
				t.Fatalf("startInstance: %v", err)
			}
			t.Cleanup(inst.stop)

			assertDiagnosticLog(t, marker, config, endpoint, "")
		})
	}
}

func TestInstanceDoesNotLogAcceptShutdownErrorsAfterStop(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "closed network connection", err: net.ErrClosed},
		{name: "end of file", err: io.EOF},
		{name: "closed pipe", err: io.ErrClosedPipe},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := managerTestConfig(9214, "stopped-accept-shutdown", nil)
			endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: 1084}
			marker := fmt.Sprintf("stopped Mieru accept shutdown %s", test.name)
			server := newShutdownErrorRuntimeServer(fmt.Errorf("%s: %w", marker, test.err))
			inst, err := startInstance(config, endpoint, server, NewTrafficStore())
			if err != nil {
				t.Fatalf("startInstance: %v", err)
			}
			t.Cleanup(inst.stop)
			server.awaitAccept(t)

			stopDone := make(chan struct{})
			go func() {
				inst.stop()
				close(stopDone)
			}()
			server.awaitStop(t)
			select {
			case <-stopDone:
			case <-time.After(time.Second):
				t.Fatal("instance stop did not complete")
			}

			assertDiagnosticLogAbsent(t, marker)
		})
	}
}

func assertDiagnosticLog(t *testing.T, reason string, config InstanceConfig, endpoint BridgeEndpoint, username string, passwords ...string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range logger.GetLogs(10240, "debug") {
			if !strings.Contains(entry, reason) {
				continue
			}
			matchesContext := true
			for _, want := range []string{strconv.Itoa(config.ID), config.Tag, net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port))} {
				if !strings.Contains(entry, want) {
					matchesContext = false
					break
				}
			}
			if !matchesContext {
				continue
			}
			if username != "" && !strings.Contains(entry, username) {
				continue
			}
			if !strings.Contains(entry, " WARNING - ") {
				t.Fatalf("diagnostic log has wrong severity: %q", entry)
			}
			for _, password := range passwords {
				if strings.Contains(entry, password) {
					t.Fatalf("diagnostic log leaked password %q: %q", password, entry)
				}
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("did not find diagnostic log containing %q for Mieru inbound %d (%s) at %s", reason, config.ID, config.Tag, fmt.Sprintf("%s:%d", endpoint.Host, endpoint.Port))
}

func assertDiagnosticLogAbsent(t *testing.T, marker string) {
	t.Helper()
	deadline := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(deadline) {
		for _, entry := range logger.GetLogs(10240, "debug") {
			if strings.Contains(entry, marker) {
				t.Fatalf("normal shutdown produced diagnostic log %q", entry)
			}
		}
		time.Sleep(time.Millisecond)
	}
}

func TestInstanceAcceptLoopAttributesTrafficToAcceptedUser(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	config := managerTestConfig(9206, "accepted-user", []User{{Name: "alice", Password: "secret"}})
	credential := BridgeCredentialFor(config.ID, config.Users[0])
	serverErr := make(chan error, 1)
	go func() { serverErr <- serveFakeTCPSocks(listener, credential) }()

	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	server := &queuedRuntimeServer{accepted: make(chan acceptedConnection, 1), stop: make(chan struct{})}
	server.accepted <- acceptedConnection{
		Conn: proxySide,
		User: "alice",
		Request: ProxyRequest{
			Command: socksConnect,
			Raw:     []byte{5, 1, 0, 1, 1, 2, 3, 4, 0, 80},
		},
	}
	store := NewTrafficStore()
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	inst, err := startInstance(config, endpoint, server, store)
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	response := make([]byte, 10)
	if _, err := io.ReadFull(clientSide, response); err != nil {
		t.Fatalf("read SOCKS response: %v", err)
	}
	if !bytes.Equal(response, []byte{5, 0, 0, 1, 127, 0, 0, 1, 0x12, 0x34}) {
		t.Fatalf("response = %v", response)
	}
	if _, err := clientSide.Write([]byte("upload")); err != nil {
		t.Fatal(err)
	}
	download := make([]byte, 8)
	if _, err := io.ReadFull(clientSide, download); err != nil {
		t.Fatal(err)
	}
	_ = clientSide.Close()
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(time.Second)
	var got TrafficDelta
	for {
		deltas, _ := store.Collect()
		for _, delta := range deltas {
			if delta.Email != "alice" || delta.InboundID != 9206 || delta.Tag != "accepted-user" {
				t.Fatalf("delta identity = %+v", delta)
			}
			got.InboundID, got.Tag, got.Email = delta.InboundID, delta.Tag, delta.Email
			got.Up += delta.Up
			got.Down += delta.Down
		}
		if got.Up == 6 && got.Down == 8 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("instance did not publish attributed traffic: %+v", got)
		}
		time.Sleep(time.Millisecond)
	}
}

func managerTestConfig(id int, tag string, users []User) InstanceConfig {
	return InstanceConfig{
		ID:           id,
		Tag:          tag,
		Listen:       "127.0.0.1",
		PortBindings: []PortBinding{{Port: 443, Protocol: TransportTCP}},
		Users:        users,
	}
}
