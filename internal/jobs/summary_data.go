package jobs

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// Thresholds that turn raw counts into something worth an admin's attention.
// Small territories trip percentage rules on one or two addresses, so every
// rule also carries a minimum count.
const (
	fatigueReviewPct = 35 // share of not-home addresses at the attempt limit
	fatigueReviewMin = 10 // ...and at least this many of them
	staleMin         = 10 // retrying addresses untouched for over 14 days
	highDNCMin       = 5  // do-not-call addresses on one map
	maxTodo          = 5
	maxWaiting       = 5
	waitingMonths    = 3
	// A status change the same person reverses this soon after is a mis-tap.
	undoWindow = 10 * time.Minute
)

// The report is held when more homes than this break the activity log's chain
// (a change whose old status is not the previous change's new status, or a home
// whose status is not its last logged one), because the log has lost changes.
const (
	logGapMin = 10
	logGapPct = 1
)

var errLogGap = errors.New("activity log does not match the homes")

// ActionItem is one line of the email's to-do list: something only an
// administrator can decide.
type ActionItem struct {
	Category string
	Text     string
	Color    string // status colour for the email's list marker
}

type reportTile struct {
	Label string
	Value string
	Color string
}

// SummaryData is everything the report email shows, written as finished text.
type SummaryData struct {
	Held         bool // the activity log failed its check, so no figures are shown
	Visits       int
	Reached      int
	Tiles        []reportTile
	Lines        []string // the period in a few one-fact lines
	Waiting      string   // headline for territories nobody has visited lately
	WaitingLines []string
	Todo         []ActionItem
	More         int // to-do items beyond the ones shown
	HowWeCount   string
}

// OnDemandReportDays is the default rolling window size for on-demand reports.
const OnDemandReportDays = 30

// ReportPeriod defines the time window for an activity report, in the
// congregation's time zone. Start is inclusive, End is exclusive.
type ReportPeriod struct {
	Start      time.Time
	End        time.Time
	Label      string // human-readable label, e.g. "February 2026" or "26 Feb – 26 Mar 2026"
	fileTag    string // used in the Excel filename, e.g. "03_26" or "20260226_20260326"
	IsOnDemand bool   // true for on-demand reports, false for scheduled monthly reports
}

// PreviousCalendarMonth returns the previous full calendar month in loc.
func PreviousCalendarMonth(loc *time.Location) ReportPeriod {
	n := time.Now().In(loc)
	rm := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
	return ReportPeriod{
		Start:   rm,
		End:     rm.AddDate(0, 1, 0),
		Label:   rm.Format("January 2006"),
		fileTag: rm.AddDate(0, 1, 0).Format("01_06"),
	}
}

// RollingDays returns the given number of days up to and including today in loc.
func RollingDays(days int, loc *time.Location) ReportPeriod {
	n := time.Now().In(loc)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	start := today.AddDate(0, 0, -days)
	return ReportPeriod{
		Start:      start,
		End:        today.AddDate(0, 0, 1),
		Label:      fmt.Sprintf("%s – %s", start.Format("2 Jan 2006"), today.Format("2 Jan 2006")),
		fileTag:    fmt.Sprintf("%s_%s", start.Format("20060102"), today.Format("20060102")),
		IsOnDemand: true,
	}
}

// previous returns the period of equal length that ends where p starts.
func (p ReportPeriod) previous() ReportPeriod {
	if !p.IsOnDemand {
		start := p.Start.AddDate(0, -1, 0)
		return ReportPeriod{Start: start, End: p.Start, Label: start.Format("January 2006")}
	}
	start := p.Start.Add(-p.End.Sub(p.Start))
	last := p.Start.AddDate(0, 0, -1)
	return ReportPeriod{
		Start:      start,
		End:        p.Start,
		Label:      fmt.Sprintf("%s – %s", start.Format("2 Jan 2006"), last.Format("2 Jan 2006")),
		IsOnDemand: true,
	}
}

// dbTime formats t the way PocketBase stores datetimes, so the strings compare
// in time order.
func dbTime(t time.Time) string {
	return t.UTC().Format(types.DefaultDateLayout)
}

// localDate formats a stored datetime in loc, or returns "" when there is none.
func localDate(stored string, loc *time.Location, layout string) string {
	t, err := types.ParseDateTime(stored)
	if err != nil || t.IsZero() {
		return ""
	}
	return t.Time().In(loc).Format(layout)
}

type logRow struct {
	Address   string `db:"address"`
	Territory string `db:"code"`
	Old       string `db:"old_status"`
	New       string `db:"new_status"`
	By        string `db:"changed_by"`
	Created   string `db:"created"`
	undone    bool
}

func isVisit(status string) bool {
	return status == "done" || status == "not_home" || status == "do_not_call"
}

// queryLog returns the congregation's status changes since from, grouped by home
// in time order, with mis-taps marked.
func queryLog(app core.App, congregationID string, from time.Time) ([]logRow, error) {
	var rows []logRow
	err := app.DB().NewQuery(`
		SELECT l.address, COALESCE(t.code, '') AS code, l.old_status, l.new_status, l.changed_by, l.created
		FROM addresses_log l
		LEFT JOIN territories t ON t.id = l.territory
		WHERE l.congregation = {:congregation} AND l.created >= {:from}
		ORDER BY l.address, l.created, l.id
	`).Bind(dbx.Params{"congregation": congregationID, "from": dbTime(from)}).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("query activity log: %w", err)
	}
	markUndone(rows)
	return rows, nil
}

// markUndone marks mis-taps: a change its author reversed within undoWindow,
// and the reversal.
func markUndone(rows []logRow) {
	for i := 1; i < len(rows); i++ {
		a, b := &rows[i-1], &rows[i]
		if a.undone || a.Address != b.Address || a.By != b.By || a.Old == a.New || b.Old != a.New || b.New != a.Old {
			continue
		}
		at, errA := types.ParseDateTime(a.Created)
		bt, errB := types.ParseDateTime(b.Created)
		if errA == nil && errB == nil && bt.Time().Sub(at.Time()) <= undoWindow {
			a.undone, b.undone = true, true
		}
	}
}

type periodActivity struct {
	visits, notHome, dnc int
	reached              int
	reachedBy            map[string]int // territory code -> homes reached
	worked               map[string]bool
}

func activityIn(rows []logRow, p ReportPeriod) periodActivity {
	start, end := dbTime(p.Start), dbTime(p.End)
	a := periodActivity{reachedBy: map[string]int{}, worked: map[string]bool{}}
	reachedHomes := map[string]bool{}
	for _, r := range rows {
		if r.undone || r.Created < start || r.Created >= end || !isVisit(r.New) {
			continue
		}
		a.visits++
		// A deleted territory leaves its log rows without a code: they count as
		// visits, but not toward any named territory.
		named := r.Territory != ""
		if named {
			a.worked[r.Territory] = true
		}
		switch r.New {
		case "not_home":
			a.notHome++
		case "do_not_call":
			a.dnc++
		case "done":
			if !reachedHomes[r.Address] {
				reachedHomes[r.Address] = true
				if named {
					a.reachedBy[r.Territory]++
				}
			}
		}
	}
	a.reached = len(reachedHomes)
	return a
}

// checkLog returns errLogGap when too many homes' logged changes do not chain
// into their current status to trust figures counted from the log.
func checkLog(app core.App, congregationID string, rows []logRow, from time.Time) error {
	var current []struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	err := app.DB().NewQuery(`SELECT id, status FROM addresses WHERE id IN
		(SELECT address FROM addresses_log WHERE congregation = {:congregation} AND created >= {:from})`).
		Bind(dbx.Params{"congregation": congregationID, "from": dbTime(from)}).All(&current)
	if err != nil {
		return fmt.Errorf("query current statuses: %w", err)
	}
	status := make(map[string]string, len(current))
	for _, a := range current {
		status[a.ID] = a.Status
	}

	homes, broken := logBreaks(rows, status)
	if broken > logGapMin && broken*100 > homes*logGapPct {
		return fmt.Errorf("%w: %d breaks across %d homes", errLogGap, broken, homes)
	}
	return nil
}

// logBreaks counts the homes in rows and the changes that do not chain: one
// whose old status is not the previous change's new status, or a home's last
// change that is not its current status. Deleted homes have no current status.
func logBreaks(rows []logRow, status map[string]string) (homes, broken int) {
	for i, r := range rows {
		first := i == 0 || rows[i-1].Address != r.Address
		last := i == len(rows)-1 || rows[i+1].Address != r.Address
		if first {
			homes++
		}
		current, exists := status[r.Address]
		if (!first && rows[i-1].New != r.Old) || (last && exists && current != r.New) {
			broken++
		}
	}
	return homes, broken
}

func queryFinished(app core.App, congregationID string, p ReportPeriod) ([]string, error) {
	var codes []string
	err := app.DB().NewQuery(`
		SELECT DISTINCT territory_code FROM territories_log
		WHERE congregation = {:congregation} AND action = 'completed'
		  AND created >= {:start} AND created < {:end}
		ORDER BY territory_code
	`).Bind(dbx.Params{"congregation": congregationID, "start": dbTime(p.Start), "end": dbTime(p.End)}).Column(&codes)
	if err != nil {
		return nil, fmt.Errorf("query finished territories: %w", err)
	}
	return codes, nil
}

type lastVisit struct {
	Code string `db:"code"`
	Last string `db:"last"` // empty when no visit is on record
}

// queryLastVisits returns every territory with homes and its last visit before
// end, oldest first.
func queryLastVisits(app core.App, congregationID string, end time.Time) ([]lastVisit, error) {
	var rows []lastVisit
	err := app.DB().NewQuery(`
		SELECT t.code, COALESCE(MAX(l.created), '') AS last
		FROM territories t
		LEFT JOIN addresses_log l ON l.territory = t.id AND l.created < {:end}
		     AND l.new_status IN ('done', 'not_home', 'do_not_call')
		WHERE t.congregation = {:congregation}
		  AND EXISTS (SELECT 1 FROM addresses a WHERE a.territory = t.id)
		GROUP BY t.id
		ORDER BY last, t.code
	`).Bind(dbx.Params{"congregation": congregationID, "end": dbTime(end)}).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("query last visits: %w", err)
	}
	return rows, nil
}

type notHomeFatigue struct {
	TerritoryCode string `db:"territory_code"`
	MaxedOut      int    `db:"maxed_out"`
	Retrying      int    `db:"retrying"`
	Stale         int    `db:"stale"` // retrying addresses not retried in >14 days
}

func (f notHomeFatigue) reviewNeeded() bool {
	return f.MaxedOut >= fatigueReviewMin && f.MaxedOut*100 >= fatigueReviewPct*(f.MaxedOut+f.Retrying)
}

func queryNotHomeFatigue(app core.App, congregationID string) ([]notHomeFatigue, error) {
	var rows []notHomeFatigue
	err := app.DB().NewQuery(`
		SELECT t.code AS territory_code,
		       SUM(CASE WHEN anh.retry_status = 'maxed_out' THEN 1 ELSE 0 END) AS maxed_out,
		       SUM(CASE WHEN anh.retry_status = 'retrying'  THEN 1 ELSE 0 END) AS retrying,
		       SUM(CASE WHEN anh.retry_status = 'retrying'
		                 AND JULIANDAY('now') - JULIANDAY(anh.updated) > 14 THEN 1 ELSE 0 END) AS stale
		FROM analytics_not_home anh
		JOIN territories t ON t.id = anh.territory
		WHERE anh.congregation = {:congregation}
		GROUP BY anh.territory
		ORDER BY territory_code
	`).Bind(dbx.Params{"congregation": congregationID}).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("query not-home fatigue: %w", err)
	}
	return rows, nil
}

type dncMap struct {
	TerritoryCode string `db:"territory_code"`
	Description   string `db:"map_description"`
	DNC           int    `db:"dnc"`
}

func queryHighDNCMaps(app core.App, congregationID string) ([]dncMap, error) {
	var rows []dncMap
	err := app.DB().NewQuery(`
		SELECT t.code AS territory_code,
		       COALESCE(NULLIF(m.description, ''), m.code) AS map_description,
		       am.dnc
		FROM analytics_maps am
		JOIN maps m ON m.id = am.id
		JOIN territories t ON t.id = am.territory
		WHERE am.congregation = {:congregation} AND am.dnc >= {:min}
		ORDER BY am.dnc DESC, t.code, m.code
	`).Bind(dbx.Params{"congregation": congregationID, "min": highDNCMin}).All(&rows)
	if err != nil {
		return nil, fmt.Errorf("query do-not-call maps: %w", err)
	}
	for i := range rows {
		rows[i].Description = stripTerritorySuffix(rows[i].Description, rows[i].TerritoryCode)
	}
	return rows, nil
}

// stripTerritorySuffix removes a trailing "(CODE)" from a map description when
// it repeats the territory code, so a line does not say "M04 ... (M04)".
func stripTerritorySuffix(description, territoryCode string) string {
	suffix := "(" + territoryCode + ")"
	if territoryCode != "" && strings.HasSuffix(description, suffix) {
		return strings.TrimSpace(strings.TrimSuffix(description, suffix))
	}
	return description
}

// BuildSummaryData counts the period's activity and the current state for the
// report email. It returns errLogGap when the activity log cannot be trusted.
func BuildSummaryData(app core.App, congregation *core.Record, period ReportPeriod) (SummaryData, error) {
	cid := congregation.Id
	prev := period.previous()

	rows, err := queryLog(app, cid, prev.Start)
	if err != nil {
		return SummaryData{}, err
	}
	if err := checkLog(app, cid, rows, prev.Start); err != nil {
		return SummaryData{}, err
	}
	finished, err := queryFinished(app, cid, period)
	if err != nil {
		return SummaryData{}, err
	}
	visits, err := queryLastVisits(app, cid, period.End)
	if err != nil {
		return SummaryData{}, err
	}
	fatigue, err := queryNotHomeFatigue(app, cid)
	if err != nil {
		return SummaryData{}, err
	}
	dnc, err := queryHighDNCMaps(app, cid)
	if err != nil {
		return SummaryData{}, err
	}

	var logStart string
	if err := app.DB().NewQuery("SELECT COALESCE(MIN(created), '') FROM addresses_log WHERE congregation = {:congregation}").
		Bind(dbx.Params{"congregation": cid}).Row(&logStart); err != nil {
		return SummaryData{}, fmt.Errorf("query log start: %w", err)
	}

	return summarize(reportInputs{rows, finished, visits, logStart, fatigue, dnc}, period, time.Now()), nil
}

type reportInputs struct {
	rows     []logRow
	finished []string
	visits   []lastVisit
	logStart string // the congregation's first logged change
	fatigue  []notHomeFatigue
	dnc      []dncMap
}

// summarize writes the email's figures and lines from what the queries returned.
func summarize(in reportInputs, period ReportPeriod, asOf time.Time) SummaryData {
	loc := period.Start.Location()
	prev := period.previous()
	now := activityIn(in.rows, period)
	d := SummaryData{Visits: now.visits, Reached: now.reached}
	if now.visits > 0 {
		d.Tiles = []reportTile{
			{"Visits", thousands(now.visits), "1f2937"},
			{"Reached", thousands(now.reached), "16a34a"},
			{"Nobody home", thousands(now.notHome), "d97706"},
			{"Do not call", thousands(now.dnc), "dc2626"},
		}
	}
	d.Lines = periodLines(now, activityIn(in.rows, prev), prev.Label, in.finished)
	cutoff := dbTime(period.End.AddDate(0, -waitingMonths, 0))
	d.Waiting, d.WaitingLines = waitingLines(in.visits, cutoff, localDate(in.logStart, loc, "January 2006"), loc)
	d.Todo, d.More = todoItems(in.fatigue, in.dnc, now.worked, in.visits, cutoff, loc)
	d.HowWeCount = fmt.Sprintf("Reached counts each home once. Visits count every visit recorded, except changes undone within 10 minutes. "+
		"Waiting longest and To do are as of %s. Dates use %s time.", asOf.In(loc).Format("2 Jan 2006"), loc)
	return d
}

func periodLines(now, before periodActivity, prevLabel string, finished []string) []string {
	if now.visits == 0 {
		return []string{"No visits recorded."}
	}
	first := fmt.Sprintf("%s reached in %s", pluralize(now.reached, "home"), pluralize(len(now.worked), "territory"))
	if before.visits > 0 {
		first += fmt.Sprintf(" (%s: %s in %d)", prevLabel, thousands(before.reached), len(before.worked))
	}
	lines := []string{first + "."}
	if len(finished) > 0 {
		lines = append(lines, "Finished: "+strings.Join(finished, ", ")+".")
	}
	if len(now.reachedBy) > 1 {
		codes := make([]string, 0, len(now.reachedBy))
		for code := range now.reachedBy {
			codes = append(codes, code)
		}
		sort.Slice(codes, func(i, j int) bool {
			if now.reachedBy[codes[i]] != now.reachedBy[codes[j]] {
				return now.reachedBy[codes[i]] > now.reachedBy[codes[j]]
			}
			return codes[i] < codes[j]
		})
		top := make([]string, 0, 3)
		for _, code := range codes[:min(3, len(codes))] {
			top = append(top, fmt.Sprintf("%s (%s)", code, thousands(now.reachedBy[code])))
		}
		lines = append(lines, "Most homes reached: "+strings.Join(top, ", ")+".")
	}
	return lines
}

// waitingLines lists the territories nobody has visited since cutoff, oldest
// first, grouped by the month of their last visit. Visits before recordsBegan
// are not known.
func waitingLines(visits []lastVisit, cutoff, recordsBegan string, loc *time.Location) (string, []string) {
	var waiting []lastVisit
	for _, v := range visits {
		if v.Last < cutoff {
			waiting = append(waiting, v)
		}
	}
	if len(waiting) == 0 {
		return "", nil
	}

	var lines []string
	group := ""
	for _, v := range waiting[:min(maxWaiting, len(waiting))] {
		label := "No visits since records began in " + recordsBegan
		if recordsBegan == "" {
			label = "No visits on record"
		}
		if month := localDate(v.Last, loc, "January 2006"); month != "" {
			label = "Last visit in " + month
		}
		if label == group {
			lines[len(lines)-1] += ", " + v.Code
			continue
		}
		group = label
		lines = append(lines, label+": "+v.Code)
	}
	if more := len(waiting) - maxWaiting; more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more.", more))
	}
	return fmt.Sprintf("%s had no visits for %d months or more.", pluralize(len(waiting), "territory"), waitingMonths), lines
}

// todoItems lists what needs an administrator's decision, most serious first:
// homes nobody answered on every try, return visits waiting in territories no one
// worked this period (those waiting longer are already under Waiting longest),
// and maps with many do-not-call homes.
func todoItems(fatigue []notHomeFatigue, dnc []dncMap, worked map[string]bool, visits []lastVisit, cutoff string, loc *time.Location) ([]ActionItem, int) {
	last := make(map[string]string, len(visits))
	for _, v := range visits {
		last[v.Code] = v.Last
	}
	var review, stale []notHomeFatigue
	for _, f := range fatigue {
		if f.reviewNeeded() {
			review = append(review, f)
		}
		if f.Stale >= staleMin && !worked[f.TerritoryCode] && last[f.TerritoryCode] >= cutoff {
			stale = append(stale, f)
		}
	}
	sort.SliceStable(review, func(i, j int) bool { return review[i].MaxedOut > review[j].MaxedOut })
	sort.SliceStable(stale, func(i, j int) bool { return stale[i].Stale > stale[j].Stale })

	notHome := statusOf("not_home").Fill
	var items []ActionItem
	for _, f := range review {
		items = append(items, ActionItem{"Nobody home after all tries", fmt.Sprintf(
			"%s: %s had nobody home on every try. Decide whether to reset them, mark them invalid, or plan a special visit.",
			f.TerritoryCode, pluralize(f.MaxedOut, "home")), notHome})
	}
	for _, f := range stale {
		items = append(items, ActionItem{"Return visits waiting", fmt.Sprintf(
			"%s: %s waiting for a return visit. Nobody has visited %s since %s.", f.TerritoryCode, pluralize(f.Stale, "home"),
			f.TerritoryCode, localDate(last[f.TerritoryCode], loc, "2 Jan 2006")), notHome})
	}
	for _, m := range dnc {
		items = append(items, ActionItem{"Many do-not-call homes", fmt.Sprintf(
			"%s, map \"%s\": %d homes asked not to be called again.", m.TerritoryCode, m.Description, m.DNC), statusOf("do_not_call").Fill})
	}
	if len(items) > maxTodo {
		return items[:maxTodo], len(items) - maxTodo
	}
	return items, 0
}

// thousands formats n with comma separators: 12345 -> "12,345".
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
