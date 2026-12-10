// The sender thread's own contract, checked against git show master:src/java/com/
// openttd/network/core/NetworkSender.java: the loop runs while the client is
// running and the socket is open, QUIT is the last packet, and anything queued
// when the loop ends is written before the thread leaves.
//
// That last rule is a DEVIATION FROM JAVA, and it is the fix for production: the
// Java loop stops on shutdown() and its queue is dropped, while its socket
// stays "open" until close() runs a line later. An embedding application that
// offers its last command and then shuts the connection down - OpenttdService
// .endGame() queueing the rcon "restart" - therefore sends that command only if
// the sender thread wins the race. Here the queue is drained first, and
// Socket.IsOpen() answers false after Close(), so the order is: write, then close.
//
// There is no Java test for this class, so this file is new coverage written
// against this source as the specification. Everything goes through a loopback
// TCP pair rather than a harness: what is being asserted is bytes on a wire.

package core_test

import "io"
import "net"
import "strings"
import "testing"
import "time"

import "openttd-admin/network/constant"
import "openttd-admin/network/core"

// isQuit is NetworkAdminSender.isQuitPacket(): the QUIT packet ends the loop.
func isQuit(packet *core.Packet) bool {
	return packet.TypeId() == int(constant.ADMIN_PACKET_ADMIN_QUIT)
}

// rconPacket is AdminSender.rcon(text): an ADMIN_PACKET_ADMIN_RCON carrying the
// command as a NUL terminated string.
func rconPacket(command string) *core.Packet {
	var packet = core.PacketToSend(constant.ADMIN_PACKET_ADMIN_RCON)
	packet.WriteString(command)
	return packet
}

// loopback is a Socket connected to an accept loop, plus the other end: the
// bytes that end reads are the bytes the sender wrote.
type loopback struct {
	socket    *core.Socket
	listener  net.Listener
	collected chan []byte
}

// newLoopback is newTcpSocket localhost plus the server side of the same pair.
// The collector drains the accepted connection until EOF, so the test can close
// the client and then read everything the sender ever wrote.
func newLoopback(t *testing.T) *loopback {
	var listener, listenError = net.Listen("tcp", "127.0.0.1:0")
	if listenError != nil {
		t.Fatalf("cannot listen: %s", listenError)
	}
	var port = listener.Addr().(*net.TCPAddr).Port

	var collected = make(chan []byte, 1)
	go func() {
		var conn, acceptError = listener.Accept()
		if acceptError != nil {
			collected <- nil
			return
		}
		var bytes, _ = io.ReadAll(conn)
		collected <- bytes
	}()

	var socket, dialError = core.NewTcpSocket("localhost", port)
	if dialError != nil {
		// The listener the helper is abandoning: t.Fatalf is the report.
		_ = listener.Close()
		t.Fatalf("cannot connect: %s", dialError)
	}
	return &loopback{socket: socket, listener: listener, collected: collected}
}

// written is everything the other end read, after waiting for the sender to
// leave and the connection to close.
func (l *loopback) written(t *testing.T, timeout time.Duration) string {
	select {
	case bytes := <-l.collected:
		return string(bytes)
	case <-time.After(timeout):
		t.Fatalf("the accepted connection never reported EOF")
		return ""
	}
}

// AwaitStoppedAndClose is the end of every case: the sender has left, so closing
// the client makes the collector's ReadAll return.
func AwaitStoppedAndClose(t *testing.T, sender *core.NetworkSender, l *loopback) string {
	sender.AwaitStopped(2000)
	if !sender.IsDone() {
		t.Errorf("the sender thread is still running after AwaitStopped(2000)")
	}
	l.socket.Close()
	return l.written(t, 2*time.Second)
}

// A packet offered after shutdown() is still written: shutdown() stops the loop,
// it does not discard what the queue holds, and the socket is only closed by the
// caller after the sender has left.
func TestQueuedPacketIsWrittenAfterShutdown(t *testing.T) {
	var l = newLoopback(t)
	defer func() { _ = l.listener.Close() }()

	var sender = core.NewNetworkSender(l.socket, isQuit, func(packet *core.Packet) {})
	sender.Startup()

	sender.Queue.Offer(rconPacket("restart"))
	sender.Queue.Offer(rconPacket("setting min_active_clients 0"))

	sender.Shutdown()
	var text = AwaitStoppedAndClose(t, sender, l)

	if !strings.Contains(text, "restart") {
		t.Errorf("the rcon offered after shutdown never reached the wire: %q", text)
	}
	if !strings.Contains(text, "setting min_active_clients 0") {
		t.Errorf("the second queued packet never reached the wire: %q", text)
	}
	if left := sender.Queue.Size(); left != 0 {
		t.Errorf("%d packet(s) still in the queue after the drain", left)
	}
}

// The QUIT packet stays the last thing on the wire, in either order: the loop
// that wrote it drains nothing further, and a drain that reaches it stops there.
func TestQuitIsTheLastPacket(t *testing.T) {
	var l = newLoopback(t)
	defer func() { _ = l.listener.Close() }()

	var sender = core.NewNetworkSender(l.socket, isQuit, func(packet *core.Packet) {})
	sender.Startup()

	sender.Queue.Offer(rconPacket("restart"))
	sender.Queue.Offer(core.PacketToSend(constant.ADMIN_PACKET_ADMIN_QUIT))
	sender.Queue.Offer(rconPacket("written after quit"))

	sender.Shutdown()
	var text = AwaitStoppedAndClose(t, sender, l)

	if !strings.Contains(text, "restart") {
		t.Errorf("the rcon queued before the quit never reached the wire: %q", text)
	}
	if strings.Contains(text, "written after quit") {
		t.Errorf("a packet queued after the quit was written anyway: %q", text)
	}
	if left := sender.Queue.Size(); left != 1 {
		t.Errorf("expected the packet after the quit to stay queued, queue holds %d", left)
	}
}

// Close() makes the socket not open, so a sender whose connection is gone stops
// instead of writing onto a dead channel. Java's isOpen() asks the channel; Go's
// net.Conn is a live value after Close, so the flag in Socket is what keeps parity.
func TestSocketIsNotOpenAfterClose(t *testing.T) {
	var l = newLoopback(t)
	defer func() { _ = l.listener.Close() }()

	if !l.socket.IsOpen() {
		t.Errorf("a connected socket reports itself closed")
	}
	l.socket.Close()
	if l.socket.IsOpen() {
		t.Errorf("a closed socket still reports itself open")
	}
	// Closing twice is not an error, as Java's close() tolerates it.
	l.socket.Close()
	if l.socket.IsOpen() {
		t.Errorf("a socket closed twice still reports itself open")
	}

	// A sender started on that socket writes nothing: its loop condition is the
	// same isOpen() Java uses.
	var sender = core.NewNetworkSender(l.socket, isQuit, func(packet *core.Packet) {})
	sender.Startup()
	sender.Queue.Offer(rconPacket("onto a closed socket"))
	var text = AwaitStoppedAndClose(t, sender, l)
	if strings.Contains(text, "onto a closed socket") {
		t.Errorf("the sender wrote onto a closed socket: %q", text)
	}
	if left := sender.Queue.Size(); left != 1 {
		t.Errorf("expected the packet to stay queued against a closed socket, queue holds %d", left)
	}
}
