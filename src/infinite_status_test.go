package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInfinityStatusShowsPublicPopulationWithoutJoining(t *testing.T) {
	app := newApp(4, nil)
	now := time.Now()
	pilot := app.infinite.public.join(fakeClient(), "PUBLIC", now)
	pilot.Score = 7
	private := newSeededInfiniteArena(42)
	private.join(fakeClient(), "PRIVATE", now).Score = 100
	app.infinite.private[infiniteRoom{&Room{}, 1}] = private
	commitPublicFixture(t, app.infinite)
	response := httptest.NewRecorder()
	app.handler().ServeHTTP(response, httptest.NewRequest("GET", "/api/infinity", nil))
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected status response: %d %v", response.Code, response.Header())
	}
	var status struct {
		Players, TankCount, Capacity int
		Leaders                      []infiniteStatusLeader
	}
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Players != 1 || status.TankCount != 1 || status.Capacity != infiniteCapacity || len(status.Leaders) != 1 || status.Leaders[0].Name != "PUBLIC" || status.Leaders[0].Score != 7 || status.Leaders[0].Rank != 1 {
		t.Fatalf("public preview leaked or changed population: %+v", status)
	}
	if len(app.infinite.connections) != 0 || app.infinite.public.players != 1 || strings.Contains(response.Body.String(), "PRIVATE") {
		t.Fatal("preview allocated a connection/tank or exposed a private arena")
	}
}

func TestInfinityStatusCapsRankedStandingsAndRejectsMutation(t *testing.T) {
	app := newApp(4, nil)
	a := app.infinite.public
	for i := range 14 {
		pilot := a.join(fakeClient(), fmt.Sprintf("Pilot %d", i), time.Now())
		pilot.Score = i
	}
	bot := a.addPilot("Bot", true, 0, 0, 1, 3)
	bot.Score = 100
	commitPublicFixture(t, app.infinite)
	response := httptest.NewRecorder()
	app.infinityStatus(response, httptest.NewRequest("GET", "/api/infinity", nil))
	var status struct {
		TankCount int
		Leaders   []infiniteStatusLeader
	}
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.TankCount != 14 || len(status.Leaders) != 10 || status.Leaders[0].Score != 13 || status.Leaders[9].Rank != 10 || status.Leaders[9].Score != 4 {
		t.Fatalf("preview standings were not the ranked top ten: %+v", status)
	}
	response = httptest.NewRecorder()
	app.infinityStatus(response, httptest.NewRequest("POST", "/api/infinity", nil))
	if response.Code != 405 || response.Header().Get("Allow") != "GET" || len(a.pilots) != 15 {
		t.Fatal("preview endpoint accepted a mutation")
	}
}

func TestPublicInfinityStandingRanksExcludeActiveAndParkedBots(t *testing.T) {
	app := newApp(4, nil)
	a := app.infinite.public
	now := time.Now()
	archived := a.join(fakeClient(), "Archived pilot", now)
	archived.Score = 7
	parked := a.addPilot("Bot", true, 0, 0, 1, 3)
	parked.ambientNumber, parked.Score = 1, 17
	parked.publicBotName()
	commitPublicFixture(t, app.infinite)
	a.remove(archived)
	if len(a.inactiveBots) != 1 || a.inactiveBots[0] != parked {
		t.Fatal("fixture did not park the bot when the last pilot left")
	}
	c := fakeClient()
	pilot := a.join(c, "Live pilot", now)
	pilot.Score = -2
	active := a.addPilot("Bot", true, pilot.X, pilot.Y, 1, 3)
	active.X, active.Y, active.ambientNumber, active.Score = pilot.X, pilot.Y, 2, 20
	active.publicBotName()
	commitPublicFixture(t, app.infinite)

	checkLeaders := func(leaders []infiniteLeader, tankCount int) {
		t.Helper()
		if tankCount != 2 || len(leaders) != 2 || leaders[0].ID != archived.ID || leaders[1].ID != pilot.ID {
			t.Fatalf("expected two ranked human pilots, got %d entries and leaders %+v", tankCount, leaders)
		}
	}
	response := httptest.NewRecorder()
	app.handler().ServeHTTP(response, httptest.NewRequest("GET", "/api/infinity", nil))
	var status struct {
		Players, TankCount int
		Leaders            []infiniteStatusLeader
	}
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	var leaders []infiniteLeader
	for i, leader := range status.Leaders {
		if leader.Rank != i+1 {
			t.Fatalf("unexpected preview rank: %+v", leader)
		}
		leaders = append(leaders, leader.infiniteLeader)
	}
	checkLeaders(leaders, status.TankCount)
	if status.Players != 1 {
		t.Fatalf("expected one connected human in status, got %d", status.Players)
	}

	drain(c)
	a.broadcast()
	var state infiniteSnapshot
	select {
	case packet := <-c.send:
		if err := json.Unmarshal(packet, &state); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("pilot did not receive a leaderboard snapshot")
	}
	checkLeaders(state.Leaders, state.TankCount)
	var humanTank, botTank infiniteTank
	for _, tank := range state.Tanks {
		switch tank.ID {
		case pilot.ID:
			humanTank = tank
		case active.ID:
			botTank = tank
		}
	}
	if humanTank.ID != pilot.ID || humanTank.Rank != 2 || botTank.ID != active.ID || !botTank.Bot {
		t.Fatalf("snapshot lost the human rank or the visible bot tank: %+v", state.Tanks)
	}
}
