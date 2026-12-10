package jobs

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden email files in testdata")

func sampleNotes() []noteRow {
	return []noteRow{
		{Map: "m1", MapName: "Blk 412 Serangoon", MapType: "multi", Territory: "T01", Floor: 5, Code: "12", Notes: "renovation", Author: "Sis Tan", Updated: "2026-11-04 11:10:00.000Z"},
		{Map: "m1", MapName: "Blk 412 Serangoon", MapType: "multi", Territory: "T01", Floor: 9, Code: "21", Notes: "装修", Updated: "2026-11-04 11:15:00.000Z"},
		{Map: "m2", MapName: "Jalan Kayu", MapType: "single", Territory: "T02", Code: "18", Notes: "Large dog, call from the gate.", Author: "Bro Lim", Updated: "2026-11-04 11:31:00.000Z"},
	}
}

// The rendered text of both emails is pinned in testdata, so any change to their
// wording or figures shows up in review. Run with -update after an intended change.
func TestEmails_Golden(t *testing.T) {
	asOf := time.Date(2026, 11, 2, 2, 0, 0, 0, singapore)
	summary := summarize(sampleInputs(), october(), asOf)
	cases := map[string]struct {
		template string
		data     any
		subject  string
	}{
		"report": {"report.html", ReportTemplateData{
			emailChrome: reportChrome("Alpha", october(), summary),
			FileName:    "ALPHA_11_26.xlsx",
			Summary:     summary,
		}, reportSubject("Alpha", october(), summary)},
		"notes": {"notes.html", notesEmail(sampleNotes(), "Alpha", singapore, asOf), "Alpha: 3 new notes"},
	}
	for name, tc := range cases {
		_, text, err := renderEmail(tc.template, tc.data)
		if err != nil {
			t.Fatal(err)
		}
		got := "Subject: " + tc.subject + "\n\n" + text + "\n"
		path := "testdata/" + name + ".golden.txt"
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run with -update to create it)", err)
		}
		if got != string(want) {
			t.Errorf("%s email changed; run go test -run TestEmails_Golden -update and review the diff.\ngot:\n%s", name, got)
		}
	}
}

func TestReportEmail_NothingToDo(t *testing.T) {
	html, _, err := renderEmail("report.html", ReportTemplateData{Summary: summarize(reportInputs{}, october(), time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"No visits recorded.", "Nothing needs a decision."} {
		if !strings.Contains(html, want) {
			t.Errorf("email missing %q", want)
		}
	}
	for _, unwanted := range []string{"Waiting longest</p>", "Visits</p>", "more."} {
		if strings.Contains(html, unwanted) {
			t.Errorf("empty report shows %q", unwanted)
		}
	}
}

func TestReportEmail_Held(t *testing.T) {
	held := SummaryData{Held: true}
	html, _, err := renderEmail("report.html", ReportTemplateData{FileName: "A.xlsx", Summary: held})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "leaves out its figures") || !strings.Contains(html, "A.xlsx") || strings.Contains(html, "To do</p>") {
		t.Error("a held report shows the note and the workbook, and no figures")
	}
	if got := reportSubject("Alpha", october(), held); got != "Alpha: October 2026 report, figures held back" {
		t.Errorf("subject = %q", got)
	}
}

func TestReportEmail_EscapesMapNames(t *testing.T) {
	in := reportInputs{dnc: []dncMap{{TerritoryCode: "W17", Description: "<b>903A</b>", DNC: 9}}}
	html, _, err := renderEmail("report.html", ReportTemplateData{Summary: summarize(in, october(), time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<b>903A</b>") || !strings.Contains(html, "&lt;b&gt;903A&lt;/b&gt;") {
		t.Error("map names must be HTML-escaped in the to-do list")
	}
}

func TestReportSubject(t *testing.T) {
	quiet := SummaryData{}
	if got := reportSubject("Woodlands North", october(), quiet); got != "Woodlands North: October 2026 report, no visits recorded" {
		t.Errorf("subject = %q", got)
	}
	busy := SummaryData{Visits: 3000, Reached: 1937}
	if got := reportSubject("Woodlands North", RollingDays(30, singapore), busy); got != "Woodlands North: activity report, 1,937 homes reached" {
		t.Errorf("subject = %q", got)
	}
	if got := reportChrome("Woodlands North", october(), SummaryData{Visits: 1, Reached: 1, More: 2, Todo: make([]ActionItem, 5)}).Preheader; got != "1 home reached, 7 things to do." {
		t.Errorf("preheader = %q", got)
	}
}
