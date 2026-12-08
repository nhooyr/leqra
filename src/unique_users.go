package main

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"
)

type uniqueUserDay struct {
	Day   string `json:"day"`
	Users int    `json:"users"`
	Total int    `json:"total"`
}

type uniqueUserSummary struct {
	TotalUniqueUsers  int             `json:"totalUniqueUsers"`
	TrackingStartedAt time.Time       `json:"trackingStartedAt"`
	Daily             []uniqueUserDay `json:"daily"`
}

type gameplayVisit struct{ owner, day string }

// Admission only queues a distinct account/day. The writer runs after the
// simulation locks are released, and failed transactions retain their visits.
type gameplayUsage struct {
	mu      sync.Mutex
	writer  sync.Mutex
	pending map[gameplayVisit]int64
	closed  bool
	started time.Time
	users   map[string]map[string]bool // In-memory servers used without a store.
}

func (r *onlineCallsignRegistry) openGameplayUsage(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []string{
		`CREATE TABLE IF NOT EXISTS gameplay_users (id INTEGER PRIMARY KEY, owner_hash TEXT NOT NULL UNIQUE, first_played INTEGER NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS gameplay_users_first_played ON gameplay_users(first_played)`,
		`CREATE TABLE IF NOT EXISTS gameplay_user_days (day TEXT NOT NULL, user_id INTEGER NOT NULL REFERENCES gameplay_users(id), PRIMARY KEY(day,user_id)) WITHOUT ROWID`,
		`CREATE TABLE IF NOT EXISTS gameplay_usage_meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	now := r.now().Unix()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO gameplay_usage_meta(key,value) VALUES('tracking_started_at',?)`, now); err != nil {
		return err
	}
	migration, err := tx.Exec(`INSERT OR IGNORE INTO gameplay_usage_meta(key,value) VALUES('account_backfill_at',?)`, now)
	if err != nil {
		return err
	}
	pending, err := migration.RowsAffected()
	if err != nil {
		return err
	}
	if pending != 0 {
		// Older keys have no reliable play dates. Count them from the migration
		// onward, leaving daily play history and already tracked accounts intact.
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO gameplay_users(owner_hash,first_played)
			SELECT token_hash,? FROM (
				SELECT token_hash FROM online_owners
				UNION ALL SELECT token_hash FROM online_expired_accounts
				UNION ALL SELECT token_hash FROM infinity_profiles
			)
		`, now); err != nil {
			return fmt.Errorf("backfill cumulative unique users: %w", err)
		}
	}
	var started int64
	if err := tx.QueryRow(`SELECT value FROM gameplay_usage_meta WHERE key='tracking_started_at'`).Scan(&started); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.usage.started = time.Unix(started, 0).UTC()
	return nil
}

func (r *onlineCallsignRegistry) recordGameplay(now time.Time, tokens ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usage.mu.Lock()
	defer r.usage.mu.Unlock()
	if r.usage.closed {
		return
	}
	if r.usage.pending == nil {
		r.usage.pending = make(map[gameplayVisit]int64)
	}
	if r.usage.started.IsZero() {
		r.usage.started = r.now().UTC().Truncate(time.Second)
	}
	for _, token := range tokens {
		hash, valid := publicTokenHash(token)
		if !valid || !r.owners[hash] || r.expired[hash] || r.revoked[hash] {
			continue
		}
		visit := gameplayVisit{owner: hash, day: now.UTC().Format(time.DateOnly)}
		if previous, exists := r.usage.pending[visit]; !exists || now.Unix() < previous {
			r.usage.pending[visit] = now.Unix()
		}
	}
}

func (r *onlineCallsignRegistry) flushGameplay() error {
	r.usage.writer.Lock()
	defer r.usage.writer.Unlock()
	r.usage.mu.Lock()
	closed := r.usage.closed
	r.usage.mu.Unlock()
	if closed {
		return nil
	}
	return r.flushGameplayLocked()
}

func (r *onlineCallsignRegistry) flushGameplayLocked() (err error) {
	u := &r.usage
	u.mu.Lock()
	if len(u.pending) == 0 {
		u.mu.Unlock()
		return nil
	}
	pending := u.pending
	u.pending = make(map[gameplayVisit]int64)
	u.mu.Unlock()
	defer func() {
		if err == nil {
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		for visit, at := range pending {
			if previous, exists := u.pending[visit]; !exists || at < previous {
				u.pending[visit] = at
			}
		}
	}()
	if r.db == nil {
		if u.users == nil {
			u.users = make(map[string]map[string]bool)
		}
		for visit := range pending {
			if u.users[visit.owner] == nil {
				u.users[visit.owner] = make(map[string]bool)
			}
			u.users[visit.owner][visit.day] = true
		}
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for visit, at := range pending {
		if _, err = tx.Exec(`INSERT INTO gameplay_users(owner_hash,first_played) VALUES(?,?) ON CONFLICT(owner_hash) DO UPDATE SET first_played=min(first_played,excluded.first_played)`, visit.owner, at); err != nil {
			return err
		}
		if _, err = tx.Exec(`INSERT OR IGNORE INTO gameplay_user_days(day,user_id) SELECT ?,id FROM gameplay_users WHERE owner_hash=?`, visit.day, visit.owner); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *onlineCallsignRegistry) closeGameplay() error {
	r.usage.writer.Lock()
	defer r.usage.writer.Unlock()
	r.usage.mu.Lock()
	r.usage.closed = true
	r.usage.mu.Unlock()
	return r.flushGameplayLocked()
}

func (r *onlineCallsignRegistry) runGameplayUsage(done <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			logGameplayUsageError(r.flushGameplay())
		}
	}
}

func logGameplayUsageError(err error) {
	if err != nil {
		log.Printf("unique-user tracking failed: %v", err)
	}
}

func (s *infiniteServer) AdminUniqueUsers(now time.Time, days int) (uniqueUserSummary, error) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return uniqueUserSummary{}, errAccountServerClosed
	}
	r := s.hub.callsigns
	r.usage.writer.Lock()
	defer r.usage.writer.Unlock()
	u := &r.usage
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return uniqueUserSummary{}, errAccountServerClosed
	}
	if u.started.IsZero() {
		u.started = r.now().UTC().Truncate(time.Second)
	}
	result := uniqueUserSummary{TrackingStartedAt: u.started, Daily: []uniqueUserDay{}}
	u.mu.Unlock()
	if err := r.flushGameplayLocked(); err != nil {
		return uniqueUserSummary{}, err
	}
	counts := make(map[string]int)
	firstDays := make(map[string]int)
	if r.db == nil {
		result.TotalUniqueUsers = len(u.users)
		for _, visits := range u.users {
			first := ""
			for day := range visits {
				counts[day]++
				if first == "" || day < first {
					first = day
				}
			}
			firstDays[first]++
		}
	} else {
		rows, err := r.db.Query(`SELECT strftime('%Y-%m-%d',first_played,'unixepoch'),COUNT(*) FROM gameplay_users GROUP BY 1`)
		if err != nil {
			return uniqueUserSummary{}, err
		}
		for rows.Next() {
			var day string
			var count int
			if err = rows.Scan(&day, &count); err != nil {
				rows.Close()
				return uniqueUserSummary{}, err
			}
			result.TotalUniqueUsers += count
			firstDays[day] = count
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return uniqueUserSummary{}, err
		}
		if days > 0 {
			rows, err := r.db.Query(`SELECT day,COUNT(*) FROM gameplay_user_days WHERE day>=? AND day<=? GROUP BY day`, now.UTC().AddDate(0, 0, 1-days).Format(time.DateOnly), now.UTC().Format(time.DateOnly))
			if err != nil {
				return uniqueUserSummary{}, err
			}
			defer rows.Close()
			for rows.Next() {
				var day string
				var count int
				if err = rows.Scan(&day, &count); err != nil {
					return uniqueUserSummary{}, err
				}
				counts[day] = count
			}
			if err = rows.Err(); err != nil {
				return uniqueUserSummary{}, err
			}
		}
	}
	total := 0
	first := now.UTC().AddDate(0, 0, 1-days).Format(time.DateOnly)
	for day, count := range firstDays {
		if day < first {
			total += count
		}
	}
	for offset := days - 1; offset >= 0; offset-- {
		day := now.UTC().AddDate(0, 0, -offset).Format(time.DateOnly)
		total += firstDays[day]
		result.Daily = append(result.Daily, uniqueUserDay{Day: day, Users: counts[day], Total: total})
	}
	return result, nil
}

// The caller owns Hub.mu. Lobby membership and disconnected reservations do
// not establish participation; a local seat can use its spectator controller.
func (h *Hub) recordRoomGameplay(r *Room, now time.Time) {
	if r == nil || r.Game == nil || r.Game.settings().Infinity || r.Game.Phase == "lobby" || r.Game.Phase == "matchOver" {
		return
	}
	var tokens []string
	for _, p := range r.Players {
		if p == nil || p.Spectating || p.Away != nil || playerKind(p) == "bot" {
			continue
		}
		controller := p
		if playerKind(p) == "local" {
			controller = p.Controller
			if controller == nil && p.Owner >= 0 && p.Owner < len(r.Players) {
				controller = r.Players[p.Owner]
			}
		}
		if !socketLive(controller) {
			continue
		}
		token := p.PublicToken
		if token == "" {
			token = controller.PublicToken
		}
		tokens = append(tokens, token)
	}
	h.callsigns.recordGameplay(now, tokens...)
}

// The caller owns infiniteServer.mu; only admitted, attached human pilots count.
func (s *infiniteServer) recordInfiniteGameplay(connection infiniteConnection, now time.Time) {
	if connection.pilot == nil || connection.observer != nil {
		return
	}
	tokens := []string{connection.pilot.publicToken}
	if connection.local != nil {
		token := connection.local.publicToken
		if token == "" {
			token = connection.pilot.publicToken
		}
		tokens = append(tokens, token)
	}
	s.hub.callsigns.recordGameplay(now, tokens...)
}
