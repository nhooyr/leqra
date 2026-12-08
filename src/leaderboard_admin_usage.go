package main

import (
	"fmt"
	"html/template"
	"strings"
	"time"
)

const leaderboardAdminUsageHTML = `{{define "usage"}}
{{if .Unavailable}}<h2 id="usage-heading">Online usage</h2><p role="status">Usage counts unavailable. Try refreshing.</p>{{else}}
<div class="usage-total"><h2 id="usage-heading">Total unique users</h2><strong id="usage-total">{{.Total}}</strong></div>
<p class="muted">Distinct player accounts across all online matches. Bots, spectators, and lobby-only connections are excluded.</p>
<p class="muted">Tracking began <time datetime="{{.TrackingDateTime}}">{{.TrackingDate}}</time>. Earlier activity is not included.</p>
<figure class="usage-chart"><figcaption><h3>Daily unique users</h3><p id="usage-chart-note" class="muted">Last 30 days, {{.FirstDay}} to {{.LastDay}} UTC. Today is incomplete. Each account counts once per day.</p></figcaption>
<div class="usage-plot"><div class="usage-axis" aria-hidden="true"><span>{{.Peak}}</span><span>0</span></div><svg id="usage-chart" viewBox="0 0 600 160" preserveAspectRatio="none" role="img" aria-labelledby="usage-chart-title" aria-describedby="usage-chart-note"><title id="usage-chart-title">Daily unique users, peak {{.Peak}}</title><line x1="0" y1="159.5" x2="600" y2="159.5"/>{{range .Days}}<rect data-date="{{.Day}}" data-count="{{.Users}}" x="{{.X}}" y="{{.Y}}" width="14" height="{{.Height}}"><title>{{.Day}}: {{.Users}} unique users</title></rect>{{end}}</svg></div>
<div class="usage-dates muted" aria-hidden="true"><span>{{.FirstDay}}</span><span>{{.LastDay}}</span></div></figure>
<figure class="usage-chart"><figcaption><h3>Cumulative unique users</h3><p id="usage-total-note" class="muted">Distinct accounts recorded by the end of each UTC day, including earlier tracked days.</p></figcaption>
<div class="usage-plot"><div class="usage-axis" aria-hidden="true"><span>{{.TotalPeak}}</span><span>0</span></div><svg id="usage-total-chart" viewBox="0 0 600 160" preserveAspectRatio="none" role="img" aria-labelledby="usage-total-title" aria-describedby="usage-total-note"><title id="usage-total-title">Cumulative unique users, peak {{.TotalPeak}}</title><line x1="0" y1="156" x2="600" y2="156"/><polyline points="{{.TotalPoints}}"/>{{range .Days}}<circle data-date="{{.Day}}" data-total="{{.Total}}" cx="{{.CenterX}}" cy="{{.TotalY}}" r="2.5"><title>{{.Day}}: {{.Total}} cumulative unique users</title></circle>{{end}}</svg></div>
<div class="usage-dates muted" aria-hidden="true"><span>{{.FirstDay}}</span><span>{{.LastDay}}</span></div></figure>
<details><summary>Daily counts</summary><div class="table"><table id="usage-daily"><caption>Unique users by UTC day</caption><thead><tr><th scope="col">Date</th><th scope="col">Daily unique users</th><th scope="col">Cumulative unique users</th></tr></thead><tbody>{{range .Days}}<tr><th scope="row">{{.Day}}</th><td>{{.Users}}</td><td>{{.Total}}</td></tr>{{end}}</tbody></table></div></details>
{{end}}
{{end}}`

const leaderboardAdminUsageCSS = `.usage-total{display:flex;justify-content:space-between;align-items:center;gap:16px;flex-wrap:wrap}.usage-total h2{margin:0}.usage-total strong{font-size:32px;color:#f4cb6b;font-variant-numeric:tabular-nums}.usage-chart{margin:24px 0 16px}.usage-chart h3{font-size:14px;margin-bottom:4px}.usage-plot{display:grid;grid-template-columns:48px minmax(0,1fr);gap:8px}.usage-axis{display:flex;flex-direction:column;justify-content:space-between;align-items:flex-end;color:#a7b6cb;font-size:12px}.usage-chart svg{width:100%;height:160px;display:block}.usage-chart rect{fill:#73c3f7}.usage-chart line{stroke:#4c6283;stroke-width:1}.usage-chart polyline{fill:none;stroke:#f4cb6b;stroke-width:2;vector-effect:non-scaling-stroke}.usage-chart circle{fill:#f4cb6b}.usage-dates{display:flex;justify-content:space-between;gap:12px;padding-left:56px;font-size:12px}#usage summary{cursor:pointer;color:#f4cb6b}#usage-daily{margin-top:12px}#usage-daily caption{text-align:left;padding:12px 8px;color:#a7b6cb}#usage-daily th{width:33.333%;font-size:14px}#usage-daily tbody th{font-weight:normal;color:#e6edf8}`

var leaderboardAdminTemplate = template.Must(template.New("page").Parse(leaderboardAdminHTML + leaderboardAdminUsageHTML))

type adminUsageDay struct {
	Day                    string
	Users, X, Y, Height    int
	Total, CenterX, TotalY int
}

type adminUsageView struct {
	Total, Peak                    int
	TotalPeak                      int
	TotalPoints                    string
	Unavailable                    bool
	TrackingDateTime, TrackingDate string
	FirstDay, LastDay              string
	Days                           []adminUsageDay
}

func (a *leaderboardAdmin) usageView() (adminUsageView, error) {
	counts, err := a.backend.AdminUniqueUsers(time.Now(), 30)
	if err != nil {
		return adminUsageView{}, err
	}
	view := adminUsageView{
		Total:            counts.TotalUniqueUsers,
		TrackingDateTime: counts.TrackingStartedAt.UTC().Format(time.RFC3339),
		TrackingDate:     counts.TrackingStartedAt.UTC().Format("2 January 2006, 15:04 UTC"),
	}
	for _, day := range counts.Daily {
		view.Peak = max(view.Peak, day.Users)
		view.TotalPeak = max(view.TotalPeak, day.Total)
	}
	var totalPoints strings.Builder
	for index, day := range counts.Daily {
		height := 0
		if day.Users > 0 {
			height = max(1, day.Users*160/view.Peak)
		}
		totalY := 156
		if view.TotalPeak > 0 {
			totalY -= day.Total * 152 / view.TotalPeak
		}
		centerX := index*20 + 10
		fmt.Fprintf(&totalPoints, "%d,%d ", centerX, totalY)
		view.Days = append(view.Days, adminUsageDay{Day: day.Day, Users: day.Users, X: index*20 + 3, Y: 160 - height, Height: height, Total: day.Total, CenterX: centerX, TotalY: totalY})
	}
	view.TotalPoints = strings.TrimSpace(totalPoints.String())
	if len(view.Days) > 0 {
		view.FirstDay = view.Days[0].Day
		view.LastDay = view.Days[len(view.Days)-1].Day
	}
	return view, nil
}

func adminUsageHTML(view adminUsageView) string {
	var rendered strings.Builder
	// The template is static, and all values are plain strings or numbers.
	_ = leaderboardAdminTemplate.ExecuteTemplate(&rendered, "usage", view)
	return rendered.String()
}
