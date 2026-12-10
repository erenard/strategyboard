// The order a shutdown leaves the wire in, checked against git show
// master:src/java/com/openttd/network/admin/NetworkAdmin.java: shutdown() quits,
// shuts the sender down, closes the socket and joins the listener thread.
//
// DEVIATION FROM JAVA, WHICH IS THE FIX FOR PRODUCTION: Java closes the socket
// in the same breath as it stops the sender, so a command the embedding
// application offered a moment earlier - OpenttdService.endGame() queueing the
// rcon "restart" before it disconnects - is written only if the sender thread
// wins the race. Here shutdown() joins the sender first, so everything the queue
// held reaches the server before the socket closes. These two tests are the
// invariant the ladder's endgame round trip depends on.

package admin_test

import "strings"
import "testing"

import "openttd-admin/network/constant"
import "openttd-admin/server"

// rconSent is the rcon text the fake server read, oldest first, in the order it
// arrived on the wire.
func rconSent(fake *server.FakeAdminServer) []string {
	var commands = []string{}
	for _, packet := range fake.Packets(constant.ADMIN_PACKET_ADMIN_RCON) {
		commands = append(commands, packet.GetPacket().ReadString())
	}
	return commands
}

// indexOf is the position of the first packet of one type in the received list.
func indexOf(fake *server.FakeAdminServer, packetType constant.PacketAdminType) int {
	var all = fake.Received()
	for i := 0; i < len(all); i++ {
		if all[i].GetWireTypeId() == int(packetType) {
			return i
		}
	}
	return -1
}

// A command offered immediately before shutdown() reaches the server: the queue
// is written, then the socket closes, not the other way round.
func TestCommandQueuedBeforeShutdownIsSent(t *testing.T) {
	var harness = newHarness(t)
	if harness == nil {
		return
	}
	defer harness.Close()
	var srv = harness.GetServer()
	var send = harness.GetSend()

	settle(harness)
	send.Rcon("restart")
	harness.GetAdmin().Shutdown()

	var commands = rconSent(srv)
	if !strings.Contains(strings.Join(commands, "\n"), "restart") {
		t.Errorf("the rcon queued before shutdown never reached the server, sent: %v", commands)
	}
	var quit = indexOf(srv, constant.ADMIN_PACKET_ADMIN_QUIT)
	if quit < 0 {
		t.Errorf("shutdown did not send the QUIT packet")
		return
	}
	var restart = indexOf(srv, constant.ADMIN_PACKET_ADMIN_RCON)
	if restart < 0 || restart > quit {
		t.Errorf("expected the rcon before the QUIT packet, got rcon at %d and quit at %d", restart, quit)
	}
}

// shutdown() returns once the sender has left, so a caller may close the
// connection right after: the QUIT packet is on the wire, and the facade says it
// is no longer connected.
func TestShutdownWaitsForTheSender(t *testing.T) {
	var harness = newHarness(t)
	if harness == nil {
		return
	}
	defer harness.Close()
	var srv = harness.GetServer()
	var send = harness.GetSend()

	settle(harness)
	harness.GetAdmin().Shutdown()

	if send.IsRunning() {
		t.Errorf("shutdown returned while the sender was still running")
	}
	if left := send.GetQueue().Size(); left != 0 {
		t.Errorf("shutdown returned with %d packet(s) still queued, none of them reached the server", left)
	}
	if len(srv.Packets(constant.ADMIN_PACKET_ADMIN_QUIT)) == 0 {
		t.Errorf("shutdown did not put the QUIT packet on the wire")
	}
	if harness.GetAdmin().IsConnected() {
		t.Errorf("the facade still reports a connection after shutdown")
	}
}
