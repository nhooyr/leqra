package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func usageSummary(t *testing.T, s *infiniteServer, now time.Time, days, total int) uniqueUserSummary {
	t.Helper()
	summary, err := s.AdminUniqueUsers(now, days)
	if err != nil || summary.TotalUniqueUsers != total || len(summary.Daily) != days {
		t.Fatalf("unique users: got %+v, error %v; want %d total, %d days", summary, err, total, days)
	}
	return summary
}

func usageOwner(t *testing.T, s *infiniteServer, name string) string {
	t.Helper()
	token, err := s.hub.callsigns.claim("", []string{name})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestUniqueUsersUTCWindowAndDurableExactTotal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite")
	s := publicStoreFixture(t, path)
	now := time.Date(2026, 12, 8, 17, 0, 0, 0, time.FixedZone("west", -8*3600)) // December 9 UTC.
	first := usageOwner(t, s, "First")
	second := usageOwner(t, s, "Second")
	_ = usageOwner(t, s, "Lobby Only")
	r := s.hub.callsigns
	r.recordGameplay(now.AddDate(0, 0, -31), first)
	r.recordGameplay(now.AddDate(0, 0, -29), second)
	r.recordGameplay(now, first, first, "invalid-key")
	if _, ok := seedLegacyAccountFixture(t, r, first, []string{"First", "Historical Alias"}); !ok {
		t.Fatal("legacy alias fixture failed")
	}
	r.recordGameplay(now, first)
	summary := usageSummary(t, s, now, 30, 2)
	if summary.Daily[0] != (uniqueUserDay{Day: "2026-11-10", Users: 1, Total: 2}) || summary.Daily[29] != (uniqueUserDay{Day: "2026-12-09", Users: 1, Total: 2}) {
		t.Fatalf("UTC window or endpoints changed: %+v", summary.Daily)
	}
	for _, day := range summary.Daily[1:29] {
		if day.Users != 0 {
			t.Fatalf("missing calendar day was not zero-filled: %+v", day)
		}
	}
	if summary.TrackingStartedAt.IsZero() || summary.TrackingStartedAt.Location() != time.UTC {
		t.Fatal("tracking initialization is missing or not UTC")
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{first, second} {
		hash, _ := publicTokenHash(token)
		if strings.Contains(string(encoded), token) || strings.Contains(string(encoded), hash) {
			t.Fatal("aggregate exposed private account identity")
		}
	}
	s.close()
	restarted := publicStoreFixture(t, path)
	again := usageSummary(t, restarted, now, 30, 2)
	if !again.TrackingStartedAt.Equal(summary.TrackingStartedAt) || again.Daily[0] != summary.Daily[0] || again.Daily[29] != summary.Daily[29] {
		t.Fatal("restart lost usage history or reset its tracking start")
	}
}

func TestUniqueUsersBackfillsStoredAccountsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite")
	migratedAt := time.Date(2026, 12, 8, 17, 0, 0, 0, time.FixedZone("west", -8*3600)) // December 9 UTC.
	priorDay := migratedAt.AddDate(0, 0, -1)
	open := func(now time.Time) *infiniteServer {
		t.Helper()
		s := newInfiniteServer(newHub(4))
		s.hub.callsigns.now = func() time.Time { return now }
		if err := s.openPublicStore(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.close)
		return s
	}
	s := open(priorDay)
	tracked := usageOwner(t, s, "Already counted")
	s.hub.callsigns.recordGameplay(priorDay, tracked)
	retired := usageOwner(t, s, "Recovered account")
	replacement := freshAccountKey(t)
	if _, err := s.rotateAccount(retired, replacement); err != nil {
		t.Fatal(err)
	}
	legacyHash, _ := publicTokenHash(freshAccountKey(t))
	expiredHash, _ := publicTokenHash(freshAccountKey(t))
	for _, fixture := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO infinity_scores(id,name,score,bot,color_index) VALUES(10000,'Legacy',7,0,0)", nil},
		{"INSERT INTO infinity_profiles(token_hash,primary_id,last_used) VALUES(?,10000,?)", []any{legacyHash, priorDay.Unix()}},
		{"INSERT INTO online_expired_accounts(token_hash) VALUES(?)", []any{expiredHash}},
		{"DELETE FROM gameplay_usage_meta WHERE key='account_backfill_at'", nil},
	} {
		if _, err := s.publicDB.Exec(fixture.query, fixture.args...); err != nil {
			t.Fatal(err)
		}
	}
	usageSummary(t, s, priorDay, 1, 1)
	s.close()

	s = open(migratedAt)
	summary := usageSummary(t, s, migratedAt, 2, 4)
	if !summary.TrackingStartedAt.Equal(priorDay) {
		t.Fatal("backfill reset the start of gameplay tracking")
	}
	if summary.Daily[0] != (uniqueUserDay{Day: "2026-12-08", Users: 1, Total: 1}) ||
		summary.Daily[1] != (uniqueUserDay{Day: "2026-12-09", Users: 0, Total: 4}) {
		t.Fatalf("backfill changed tracked history or added gameplay visits: %+v", summary.Daily)
	}
	replacementHash, _ := publicTokenHash(replacement)
	for _, hash := range []string{replacementHash, legacyHash, expiredHash} {
		var firstCounted int64
		if err := s.publicDB.QueryRow("SELECT first_played FROM gameplay_users WHERE owner_hash=?", hash).Scan(&firstCounted); err != nil ||
			firstCounted != migratedAt.Unix() {
			t.Fatalf("stored account was not counted as of migration: timestamp %d, error %v", firstCounted, err)
		}
	}
	_ = usageOwner(t, s, "Registered after migration")
	s.close()

	nextDay := migratedAt.AddDate(0, 0, 1)
	s = open(nextDay)
	usageSummary(t, s, nextDay, 1, 4)
	s.hub.callsigns.recordGameplay(nextDay, replacement)
	if today := usageSummary(t, s, nextDay, 1, 4).Daily[0]; today.Users != 1 || today.Total != 4 {
		t.Fatalf("gameplay double-counted a backfilled account: %+v", today)
	}
}

func TestUniqueUsersFailedBackfillCanRetry(t *testing.T) {
	s := publicStoreFixture(t, filepath.Join(t.TempDir(), "usage.sqlite"))
	_ = usageOwner(t, s, "Existing account")
	for _, query := range []string{
		"DELETE FROM gameplay_usage_meta WHERE key='account_backfill_at'",
		"CREATE TRIGGER reject_account_backfill BEFORE INSERT ON gameplay_users BEGIN SELECT RAISE(ABORT,'backfill unavailable'); END",
	} {
		if _, err := s.publicDB.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.hub.callsigns.openGameplayUsage(s.publicDB); err == nil {
		t.Fatal("failed account backfill reported success")
	}
	var marked int
	if err := s.publicDB.QueryRow("SELECT COUNT(*) FROM gameplay_usage_meta WHERE key='account_backfill_at'").Scan(&marked); err != nil || marked != 0 {
		t.Fatalf("failed backfill left a migration marker: %d, %v", marked, err)
	}
	if _, err := s.publicDB.Exec("DROP TRIGGER reject_account_backfill"); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.callsigns.openGameplayUsage(s.publicDB); err != nil {
		t.Fatal(err)
	}
	usageSummary(t, s, time.Now(), 1, 1)
}

func TestUniqueUsersFailedFlushRollsBackAndRetries(t *testing.T) {
	s := publicStoreFixture(t, filepath.Join(t.TempDir(), "usage.sqlite"))
	now := time.Now()
	first, second := usageOwner(t, s, "First"), usageOwner(t, s, "Second")
	s.hub.callsigns.recordGameplay(now, first, second)
	if _, err := s.publicDB.Exec(`CREATE TRIGGER reject_usage BEFORE INSERT ON gameplay_user_days BEGIN SELECT RAISE(ABORT,'usage unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdminUniqueUsers(now, 30); err == nil {
		t.Fatal("failed usage commit reported a successful aggregate")
	}
	var count int
	if err := s.publicDB.QueryRow(`SELECT COUNT(*) FROM gameplay_users`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed daily insertion left partial users: %d, %v", count, err)
	}
	if _, err := s.publicDB.Exec(`DROP TRIGGER reject_usage`); err != nil {
		t.Fatal(err)
	}
	if summary := usageSummary(t, s, now, 1, 2); summary.Daily[0].Users != 2 {
		t.Fatal("failed transaction discarded pending visits")
	}
}

func TestUniqueUsersKeyRecoveryPreservesIdentityAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite")
	s := publicStoreFixture(t, path)
	now := time.Now().UTC()
	old := usageOwner(t, s, "Recoverable")
	s.hub.callsigns.recordGameplay(now, old) // Deliberately still queued at rotation.
	replacement := freshAccountKey(t)
	if _, err := s.rotateAccount(old, replacement); err != nil {
		t.Fatal(err)
	}
	s.hub.callsigns.recordGameplay(now.AddDate(0, 0, 1), old, replacement)
	summary := usageSummary(t, s, now.AddDate(0, 0, 1), 2, 1)
	if summary.Daily[0].Users != 1 || summary.Daily[1].Users != 1 {
		t.Fatalf("recovery split or lost daily identity: %+v", summary)
	}
	var stored string
	if err := s.publicDB.QueryRow(`SELECT owner_hash FROM gameplay_users`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if hash, _ := publicTokenHash(replacement); stored != hash {
		t.Fatal("recovery did not update durable account association")
	}
	s.close()
	restarted := publicStoreFixture(t, path)
	restarted.hub.callsigns.recordGameplay(now.AddDate(0, 0, 1), replacement)
	usageSummary(t, restarted, now.AddDate(0, 0, 1), 2, 1)
}

func TestUniqueUsersRecoveryFailureRetainsOriginalIdentity(t *testing.T) {
	s := publicStoreFixture(t, filepath.Join(t.TempDir(), "usage.sqlite"))
	now := time.Now()
	old := usageOwner(t, s, "Recoverable")
	s.hub.callsigns.recordGameplay(now, old)
	if _, err := s.publicDB.Exec(`CREATE TRIGGER reject_usage_recovery BEFORE UPDATE ON gameplay_users BEGIN SELECT RAISE(ABORT,'recovery unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rotateAccount(old, freshAccountKey(t)); err == nil {
		t.Fatal("failed usage identity migration did not reject the recovery")
	}
	if _, err := s.accountInfo(old); err != nil {
		t.Fatal("failed recovery revoked the original account")
	}
	usageSummary(t, s, now, 1, 1)
}

func TestUniqueUsersFixedAdmissionsAndSpectatorPromotion(t *testing.T) {
	h, clients, room := makeRoom(t, 2)
	s := newInfiniteServer(h)
	t.Cleanup(s.close)
	now := time.Now()
	viewer := fakeClient()
	h.addClient(viewer)
	action(t, h, viewer, map[string]any{"type": "join", "code": room.Code, "name": "Viewer", "spectating": true})
	action(t, h, clients[0], map[string]any{"type": "add", "kind": "bot", "name": "Bot"})
	usageSummary(t, s, now, 1, 0)
	readyAll(t, h, clients[1:])
	action(t, h, clients[0], map[string]any{"type": "start"})
	if room.Game.Phase == "lobby" {
		t.Fatal("fixed match did not start", drain(clients[0]))
	}
	usageSummary(t, s, now, 1, 2)
	// Rejected joins and observers cannot inflate a running room's users.
	failed := fakeClient()
	h.addClient(failed)
	action(t, h, failed, map[string]any{"type": "join", "code": "BAD", "name": "Rejected"})
	usageSummary(t, s, now, 1, 2)
	action(t, h, viewer, map[string]any{"type": "spectate", "spectating": false})
	if viewer.player.Spectating {
		t.Fatal("viewer did not join gameplay", drain(viewer))
	}
	usageSummary(t, s, now, 1, 3)
	old := clients[0].player
	h.removeClient(clients[0])
	resumed := fakeClient()
	h.addClient(resumed)
	action(t, h, resumed, map[string]any{"type": "join", "code": room.Code, "name": old.Name, "token": old.Token})
	if resumed.player != old {
		t.Fatal("original player did not reconnect", drain(resumed))
	}
	usageSummary(t, s, now, 1, 3)
}

func TestUniqueUsersTicksDoNotWaitForAnalyticsWriter(t *testing.T) {
	h, clients, room := makeRoom(t, 2)
	s := newInfiniteServer(h)
	t.Cleanup(s.close)
	readyAll(t, h, clients[1:])
	action(t, h, clients[0], map[string]any{"type": "start"})
	if room.Game.Phase == "lobby" {
		t.Fatal("fixed match did not start")
	}
	_, _, _ = savedPublicJoin(t, s, infiniteMessage{Name: "Public"})
	now := time.Now()
	s.hub.callsigns.usage.writer.Lock()
	done := make(chan struct{})
	go func() {
		h.tick(now)
		s.step(now)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("game simulation waited for the analytics writer")
	}
	s.hub.callsigns.usage.writer.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("simulation did not finish after releasing the writer")
	}
	usageSummary(t, s, now, 1, 3)
}

func TestUniqueUsersShutdownDrainsPendingAndRejectsLateVisits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.sqlite")
	s := publicStoreFixture(t, path)
	now := time.Now()
	first, late := usageOwner(t, s, "First"), usageOwner(t, s, "Late")
	s.hub.callsigns.recordGameplay(now, first)
	s.close()
	s.hub.callsigns.recordGameplay(now, late)
	restarted := publicStoreFixture(t, path)
	summary := usageSummary(t, restarted, now, 1, 1)
	if summary.Daily[0].Users != 1 || summary.Daily[0].Total != 1 {
		t.Fatal("shutdown lost pending visits or accepted late visits")
	}
}

func TestUniqueUsersFixedIndependentLocalSeatAndMidnight(t *testing.T) {
	s := newInfiniteServer(newHub(4))
	t.Cleanup(s.close)
	h := s.hub
	primary, local := usageOwner(t, s, "Primary"), usageOwner(t, s, "Wing")
	c := fakeClient()
	h.addClient(c)
	action(t, h, c, map[string]any{"type": "create", "name": "Primary", "publicToken": primary, "independentAccounts": true})
	action(t, h, c, map[string]any{"type": "add", "kind": "local", "name": "Wing", "localPublicToken": local, "independentAccounts": true})
	action(t, h, c, map[string]any{"type": "add", "kind": "bot", "name": "Bot"})
	room := c.room
	room.Game.Rules.TeamMode = "ffa"
	before := time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour - time.Millisecond)
	start, _ := json.Marshal(map[string]any{"type": "start"})
	if err := h.handle(c, start, before); err != nil || room.Game.Phase == "lobby" {
		t.Fatalf("paired match did not start: %v, %v", err, drain(c))
	}
	// P1 watches while P2 continues on the same connected controller.
	action(t, h, c, map[string]any{"type": "spectate", "spectating": true})
	room.LastAction = before
	h.tick(before)
	h.tick(before.Add(time.Millisecond))
	summary := usageSummary(t, s, before.Add(time.Millisecond), 2, 2)
	if summary.Daily[0].Users != 2 || summary.Daily[1].Users != 1 {
		t.Fatalf("UTC rollover counted a spectator or missed active P2: %+v", summary.Daily)
	}
}

func TestUniqueUsersInfinityAdmissionPairsMidnightAndReservations(t *testing.T) {
	s := publicStoreFixture(t, filepath.Join(t.TempDir(), "usage.sqlite"))
	before := time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour - time.Millisecond)
	primary, local := usageOwner(t, s, "Primary"), usageOwner(t, s, "Wing")
	pair, client, reject := tryInfinityReconnect(t, s, infiniteMessage{Name: "Primary", LocalName: "Wing", PublicToken: primary, LocalPublicToken: local, IndependentAccounts: true}, before)
	if reject != "" || pair.local == nil {
		t.Fatal("independent Infinity pair failed", reject)
	}
	usageSummary(t, s, before, 1, 2)
	// Keep the live pair active across midnight. A reserved/disconnected pilot
	// and background bots do not count on a new day.
	pair.pilot.activeAt, pair.local.activeAt = before, before
	s.step(before)
	s.step(before.Add(time.Millisecond))
	summary := usageSummary(t, s, before.Add(time.Millisecond), 2, 2)
	if summary.Daily[0].Users != 2 || summary.Daily[1].Users != 2 {
		t.Fatalf("Infinity UTC rollover lost connected humans: %+v", summary.Daily)
	}
	s.disconnect(client, before.Add(time.Second))
	s.step(before.Add(24*time.Hour + time.Millisecond))
	summary = usageSummary(t, s, before.Add(24*time.Hour+time.Millisecond), 1, 2)
	if summary.Daily[0].Users != 0 {
		t.Fatal("disconnected reservation counted as current gameplay")
	}
}

func TestUniqueUsersPrivateInfinityStartsAtPilotAdmission(t *testing.T) {
	s, clients, room := startInfinityReconnectRoom(t, 1, true)
	t.Cleanup(s.close)
	now := time.Now()
	usageSummary(t, s, now, 1, 0)
	connection, _, reject := tryInfinityReconnect(t, s, infiniteMessage{Code: room.Code, Token: clients[0].player.Token}, now)
	if reject != "" || connection.local == nil {
		t.Fatal("private Infinity pair failed", reject)
	}
	// This legacy pair shares one account, even though it has two tank names.
	usageSummary(t, s, now, 1, 1)
}

func TestUniqueUsersConcurrentDeduplicationAndClosedServer(t *testing.T) {
	s := publicStoreFixture(t, filepath.Join(t.TempDir(), "usage.sqlite"))
	now := time.Now()
	token := usageOwner(t, s, "Concurrent")
	var workers sync.WaitGroup
	for range 12 {
		workers.Go(func() {
			for range 12 {
				s.hub.callsigns.recordGameplay(now, token)
				if err := s.hub.callsigns.flushGameplay(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	workers.Wait()
	if summary := usageSummary(t, s, now, 1, 1); summary.Daily[0].Users != 1 {
		t.Fatal("concurrent reconnects inflated the daily count")
	}
	s.close()
	if _, err := s.AdminUniqueUsers(now, 1); !errors.Is(err, errAccountServerClosed) {
		t.Fatalf("closed server returned an aggregate: %v", err)
	}
}
