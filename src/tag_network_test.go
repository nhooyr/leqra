package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Available only in the opt-in local browser/device test server.
func handleTagFixture(app *App, w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/_fixture/tag" || r.Method != http.MethodPost {
		return false
	}
	var request struct {
		Code   string `json:"code"`
		Owner  int    `json:"owner"`
		Player int    `json:"player"`
		Action string `json:"action"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&request) != nil {
		http.Error(w, "invalid fixture request", http.StatusBadRequest)
		return true
	}
	app.hub.mu.Lock()
	defer app.hub.mu.Unlock()
	room := app.hub.rooms[request.Code]
	if room == nil || !room.Game.tagMode() || request.Player < 0 || request.Player >= maxTanks || request.Owner < 0 || request.Owner >= maxTanks {
		http.Error(w, "Tag room or player missing", http.StatusBadRequest)
		return true
	}
	g := room.Game
	if request.Action == "setup" {
		g.Phase, g.PhaseTime, g.Clock = "playing", 0, 75
		g.Bullets, g.Pickups = nil, nil
		g.SpawnClock = 999
		g.World.Walls = []Wall{{-4, -4, g.World.Width + 8, 8, "h", 0}, {-4, g.World.Height - 4, g.World.Width + 8, 8, "h", g.World.Height}, {-4, -4, 8, g.World.Height + 8, "v", 0}, {g.World.Width - 4, -4, 8, g.World.Height + 8, "v", g.World.Width}}
		g.buildNavigation()
		g.Objectives.Owner = request.Owner
		for id, tank := range g.Tanks {
			if tank != nil {
				tank.X, tank.Y, tank.Angle = 150+float64(id)*130, 250, 0
				tank.Invulnerable, tank.TagProtection, tank.SpawnProtected = 0, 0, false
				tank.Cooldown, tank.Bot = 0, false
				g.Scores[id] = 0
			}
		}
		g.ensureTagHolder()
	} else if request.Action == "laser" && g.Tanks[request.Player] != nil {
		g.grantPower(g.Tanks[request.Player], "laser")
	} else if request.Action == "end" {
		g.Clock = 0
	} else {
		http.Error(w, "unknown Tag fixture action", http.StatusBadRequest)
		return true
	}
	for _, p := range room.members() {
		if p.Client != nil {
			p.Client.mapGeneration = -1
			app.hub.sendState(p.Client, room)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(app.hub.stateWire(room))
	return true
}

// Exercise the actual WebSocket handler, including host-owned rules and input,
// then verify both clients receive the same nonlethal transfer and protection.
func TestTagOnlineClientsShareTransfersAndProtection(t *testing.T) {
	app := newApp(4, nil)
	t.Cleanup(app.hub.close)
	t.Cleanup(app.infinite.close)
	server := httptest.NewServer(app.handler())
	t.Cleanup(server.Close)
	send := func(conn net.Conn, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(maskedFrame(1, true, data)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(reader *bufio.Reader, kind string) map[string]json.RawMessage {
		t.Helper()
		for range 20 {
			var packet map[string]json.RawMessage
			readInfinitePacket(t, reader, &packet)
			var packetType string
			_ = json.Unmarshal(packet["type"], &packetType)
			if packetType == "error" {
				t.Fatalf("socket rejected Tag request: %s", packet)
			}
			if packetType == kind {
				return packet
			}
		}
		t.Fatalf("did not receive %s", kind)
		return nil
	}
	dial := func() (net.Conn, *bufio.Reader) {
		t.Helper()
		host := strings.TrimPrefix(server.URL, "http://")
		conn, err := net.Dial("tcp", host)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nOrigin: %s\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", host, server.URL)
		if err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(conn)
		response, err := http.ReadResponse(reader, &http.Request{Method: "GET"})
		if err != nil || response.StatusCode != http.StatusSwitchingProtocols {
			t.Fatal("WebSocket upgrade failed", response, err)
		}
		read(reader, "server_hello")
		send(conn, map[string]any{"type": "client_hello", "protocol": protocolVersion, "version": version})
		read(reader, "client_ready")
		return conn, reader
	}
	host, hostReader := dial()
	send(host, map[string]any{"type": "create", "name": "Tag Host"})
	welcome := read(hostReader, "welcome")
	var code string
	_ = json.Unmarshal(welcome["room"], &code)
	guest, guestReader := dial()
	send(guest, map[string]any{"type": "join", "code": code, "name": "Tag Guest"})
	read(guestReader, "welcome")
	rules := defaultRules()
	rules.Mode, rules.PickupRate = "tag", "off"
	send(host, map[string]any{"type": "rules", "rules": rules})
	send(host, map[string]any{"type": "ping", "t": 1})
	read(hostReader, "pong")
	send(guest, map[string]any{"type": "ready", "ready": true})
	send(guest, map[string]any{"type": "ping", "t": 2})
	read(guestReader, "pong")
	send(host, map[string]any{"type": "start"})
	send(host, map[string]any{"type": "ping", "t": 3})
	read(hostReader, "pong")
	app.hub.mu.Lock()
	r := app.hub.rooms[code]
	g := r.Game
	if !g.tagMode() || g.Phase != "countdown" || len(r.members()) != 2 {
		app.hub.mu.Unlock()
		t.Fatal("online Tag match did not start")
	}
	g.Phase, g.PhaseTime = "playing", 0
	g.World.Walls = nil
	g.spatial = nil
	g.Objectives.Owner = 0
	g.ensureTagHolder()
	for id, tank := range g.Tanks {
		if tank != nil {
			tank.X, tank.Y, tank.Angle = 100+float64(id)*100, 200, 0
			tank.Invulnerable, tank.SpawnProtected = 0, false
		}
	}
	app.hub.mu.Unlock()
	// The host's fire travels through the real wire and ordinary projectile path.
	send(host, map[string]any{"type": "input", "seq": 1, "fire": true, "aimOnly": true, "aimX": 1})
	send(host, map[string]any{"type": "ping", "t": 4})
	read(hostReader, "pong")
	app.hub.mu.Lock()
	var inputs [maxTanks]Input
	inputs[0] = r.Players[0].Input
	for range 20 {
		g.step(tickDT, inputs, r.Players)
		inputs[0].Fire = false
	}
	if g.Objectives.Owner != 1 || g.Scores[1] != 1 || !g.Tanks[1].Alive {
		app.hub.mu.Unlock()
		t.Fatal("network fire did not produce a nonlethal Tag transfer")
	}
	// Former IT hits new IT and earns protection, which both clients must see.
	g.hurt(g.Tanks[1], &Bullet{Owner: 0})
	app.hub.sendState(r.Players[0].Client, r)
	app.hub.sendState(r.Players[1].Client, r)
	app.hub.mu.Unlock()
	for _, reader := range []*bufio.Reader{hostReader, guestReader} {
		for {
			state := read(reader, "state")
			var objective ObjectiveState
			_ = json.Unmarshal(state["objectives"], &objective)
			if objective.Mode != "tag" || objective.Owner != 1 {
				continue // Older queued state from the start action.
			}
			var tanks []Tank
			var scores [maxTanks]int
			_ = json.Unmarshal(state["tanks"], &tanks)
			_ = json.Unmarshal(state["scores"], &scores)
			if scores[1] != 1 {
				continue
			}
			if len(tanks) != 2 || tanks[0].TagProtection != 2 || tanks[0].Color != tankColors[0] || tanks[1].Color != tankColors[1] || !tanks[1].Alive || scores[1] != 1 {
				t.Fatal("clients did not receive matching Tag state")
			}
			break
		}
	}
}
