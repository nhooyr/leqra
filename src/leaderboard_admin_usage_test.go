package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLeaderboardAdminUsageServerRenderedAndUnfiltered(t *testing.T) {
	start := time.Date(2026, 10, 1, 16, 45, 0, 0, time.FixedZone("local", -8*60*60))
	counts := uniqueUserSummary{TotalUniqueUsers: 137, TrackingStartedAt: start}
	for day := range 30 {
		users := 0
		total := 126
		if day == 28 {
			users = 11
		} else if day == 29 {
			users = 3
		}
		if day >= 28 {
			total = 137
		}
		counts.Daily = append(counts.Daily, uniqueUserDay{Day: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC).AddDate(0, 0, day).Format("2006-01-02"), Users: users, Total: total})
	}
	backend := &testLeaderboardAdminBackend{usage: &counts}
	admin, err := newLeaderboardAdmin(backend)
	if err != nil {
		t.Fatal(err)
	}
	response := adminTestRequest(admin, "GET", "/", "", nil)
	page := response.Body.String()
	if response.Code != 200 || backend.usageDays != 30 {
		t.Fatalf("dashboard status=%d days=%d", response.Code, backend.usageDays)
	}
	for _, text := range []string{
		`id="usage-total">137`, `id="usage-chart"`, `id="usage-total-chart"`, `role="img"`,
		`datetime="2026-10-02T00:45:00Z"`, `2 October 2026, 00:45 UTC`,
		`Total includes existing accounts added in a one-time backfill`, `Daily gameplay tracking began`, `Today is incomplete.`,
		`id="usage-daily"`, `<caption>Unique users by UTC day</caption>`,
		`<th scope="row">2026-11-09</th><td>0</td><td>126</td>`,
		`<th scope="row">2026-12-08</th><td>3</td><td>137</td>`,
		`<title>2026-12-07: 11 unique users</title>`,
		`<title>2026-12-08: 137 cumulative unique users</title>`,
	} {
		if !strings.Contains(page, text) {
			t.Errorf("server-rendered usage missing %q", text)
		}
	}
	if strings.Count(page, "data-count=") != 30 || strings.Count(page, "data-total=") != 30 || strings.Contains(page, "{{") {
		t.Fatal("dashboard omitted daily bars or left an unrendered template")
	}
	var unfiltered string
	for _, pattern := range []string{"", "NO_MATCHES"} {
		response = adminTestRequest(admin, "GET", "/api/leaderboard?pattern="+pattern, "", nil)
		var data struct{ UsageHTML string }
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &data) != nil || data.UsageHTML == "" {
			t.Fatalf("refresh did not include rendered usage: %s", response.Body)
		}
		if unfiltered == "" {
			unfiltered = data.UsageHTML
		} else if data.UsageHTML != unfiltered {
			t.Fatal("callsign filtering changed global unique-user metrics")
		}
	}
}

func TestLeaderboardAdminUsageEmptyChartAndSafeErrors(t *testing.T) {
	backend := &testLeaderboardAdminBackend{}
	admin, err := newLeaderboardAdmin(backend)
	if err != nil {
		t.Fatal(err)
	}
	page := adminTestRequest(admin, "GET", "/", "", nil).Body.String()
	if strings.Count(page, `height="0"`) != 30 || strings.Contains(page, "NaN") || strings.Contains(page, "+Inf") {
		t.Fatal("empty daily counts did not render a zero-height chart")
	}
	backend.usageErr = errors.New("private SQL database path")
	for _, path := range []string{"/", "/api/leaderboard"} {
		response := adminTestRequest(admin, "GET", path, "", nil)
		if response.Code != 200 || !strings.Contains(response.Body.String(), "Usage counts unavailable") || strings.Contains(response.Body.String(), "private SQL") {
			t.Fatalf("usage error response: %d %s", response.Code, response.Body)
		}
	}
	response := adminTestRequest(admin, "GET", "/api/leaderboard", "", nil)
	var data struct {
		CSRFToken string `json:"csrfToken"`
		Entries   []leaderboardAdminEntry
	}
	if json.Unmarshal(response.Body.Bytes(), &data) != nil || data.CSRFToken == "" || len(data.Entries) != 3 {
		t.Fatal("usage failure disabled the leaderboard")
	}
	response = adminTestRequest(admin, "POST", "/api/reset", `{}`, map[string]string{"Content-Type": "application/json", "X-Leqra-Admin-CSRF": data.CSRFToken})
	if response.Code != 200 || backend.resets != 1 {
		t.Fatal("usage failure disabled admin actions")
	}
}

func TestLeaderboardAdminUsageEscapesLabelsAndKeepsSmallCountsVisible(t *testing.T) {
	backend := &testLeaderboardAdminBackend{usage: &uniqueUserSummary{
		TrackingStartedAt: time.Now(),
		Daily:             []uniqueUserDay{{Day: `<script>alert(1)</script>`, Users: 1}, {Day: "peak", Users: 1000000}},
	}}
	admin, err := newLeaderboardAdmin(backend)
	if err != nil {
		t.Fatal(err)
	}
	view, err := admin.usageView()
	if err != nil {
		t.Fatal(err)
	}
	if view.Days[0].Height != 1 || view.Days[1].Height != 160 {
		t.Fatalf("bar heights: %v", view.Days)
	}
	page := adminUsageHTML(view)
	if strings.Contains(page, `<script>alert`) || !strings.Contains(page, "&lt;script&gt;") {
		t.Fatalf("usage label was not escaped: %s", page)
	}
}
