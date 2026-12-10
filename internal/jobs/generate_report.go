package jobs

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"ministry-mapper/internal/handlers"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/getsentry/sentry-go"
	"github.com/mailersend/mailersend-go"
)

// sendEmailWithRetry retries a MailerSend send call up to 3 times with exponential backoff.
func sendEmailWithRetry(send func() error) error {
	delays := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}
	var err error
	for attempt := 0; attempt <= len(delays); attempt++ {
		err = send()
		if err == nil {
			return nil
		}
		if attempt < len(delays) {
			log.Printf("Email send attempt %d failed: %v — retrying in %s", attempt+1, err, delays[attempt])
			time.Sleep(delays[attempt])
		}
	}
	return fmt.Errorf("email send failed after %d attempts: %w", len(delays)+1, err)
}

type ReportTemplateData struct {
	emailChrome
	FileName string
	Summary  SummaryData
}

func GenerateMonthlyReport(app core.App) {
	log.Println("Starting monthly report generation...")

	congregations, err := app.FindRecordsByFilter("congregations", "", "", 0, 0)
	if err != nil {
		log.Printf("Failed to fetch congregations: %v", err)
		return
	}

	for _, congregation := range congregations {
		if err := GenerateAndSendCongregationReport(app, congregation); err != nil {
			log.Printf("Failed to generate and send report for congregation %s: %v", congregation.Get("code"), err)
		}
	}

	log.Println("Monthly report generation completed.")
}

// GenerateAndSendCongregationReport emails last month's report to all
// administrators of the congregation. Used by the monthly scheduled job.
func GenerateAndSendCongregationReport(app core.App, congregation *core.Record) error {
	recipients, err := fetchCongregationRecipients(app, congregation.Id)
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		return fmt.Errorf("no administrator recipients found for congregation %s — report not sent", congregation.Get("code"))
	}
	period := PreviousCalendarMonth(loadCongregationLocation(congregation))
	summary, filename, content, err := buildReport(app, congregation, period)
	if err != nil {
		return err
	}
	return sendReport(congregation, recipients, period, summary, filename, content)
}

// GenerateAndSendCongregationReportToUser emails the last 30 days' report to the
// one administrator who asked for it. Used by the on-demand report endpoint.
func GenerateAndSendCongregationReportToUser(app core.App, congregation *core.Record, recipient *core.Record) error {
	email, _ := recipient.Get("email").(string)
	if email == "" {
		return fmt.Errorf("recipient has no email address")
	}
	name, _ := recipient.Get("name").(string)
	period := RollingDays(OnDemandReportDays, loadCongregationLocation(congregation))
	summary, filename, content, err := buildReport(app, congregation, period)
	if err != nil {
		return err
	}
	return sendReport(congregation, []Recipient{{Email: email, Name: name}}, period, summary, filename, content)
}

// buildReport recounts the congregation's maps, so the email and the workbook read
// current progress, then counts the email's figures and builds the workbook. When
// the activity log fails its check the email leaves its figures out, but the
// workbook, which does not read the log, still goes.
func buildReport(app core.App, congregation *core.Record, period ReportPeriod) (SummaryData, string, []byte, error) {
	drifted, err := handlers.RecountCongregation(app, congregation.Id)
	if err != nil {
		return SummaryData{}, "", nil, fmt.Errorf("recount maps: %w", err)
	}
	if drifted > 0 {
		sentry.CaptureMessage(fmt.Sprintf("report recount corrected %d maps in congregation %s", drifted, congregation.Get("code")))
	}
	summary, err := BuildSummaryData(app, congregation, period)
	if errors.Is(err, errLogGap) {
		sentry.CaptureException(fmt.Errorf("report figures held for %s: %w", congregation.Get("code"), err))
		summary, err = SummaryData{Held: true}, nil
	}
	if err != nil {
		return SummaryData{}, "", nil, fmt.Errorf("report for %s: %w", congregation.Get("code"), err)
	}
	filename, content, err := generateReportBuffer(app, congregation, period)
	if err != nil {
		return SummaryData{}, "", nil, err
	}
	return summary, filename, content, nil
}

// reportChrome fills the shared email frame for a report: the inbox preview
// line, the title block and the footer.
func reportChrome(congregationName string, period ReportPeriod, summary SummaryData) emailChrome {
	kicker := "Monthly report"
	if period.IsOnDemand {
		kicker = "Activity report"
	}
	preheader := reachedPhrase(summary) + ", " + todoPhrase(len(summary.Todo)+summary.More) + "."
	if summary.Held {
		preheader = "The workbook is attached."
	}
	return emailChrome{
		Preheader: preheader,
		Kicker:    kicker,
		Title:     congregationName,
		Subtitle:  period.Label,
		Footer:    fmt.Sprintf("Sent to administrators of %s. Reply to this email if a figure looks wrong.", congregationName),
	}
}

func reportSubject(congregationName string, period ReportPeriod, summary SummaryData) string {
	kind := period.Label + " report"
	if period.IsOnDemand {
		kind = "activity report"
	}
	return fmt.Sprintf("%s: %s, %s", congregationName, kind, reachedPhrase(summary))
}

func reachedPhrase(summary SummaryData) string {
	if summary.Held {
		return "figures held back"
	}
	if summary.Visits == 0 {
		return "no visits recorded"
	}
	return pluralize(summary.Reached, "home") + " reached"
}

func todoPhrase(n int) string {
	if n == 0 {
		return "nothing to do"
	}
	return pluralize(n, "thing") + " to do"
}

func sendReport(congregation *core.Record, recipients []Recipient, period ReportPeriod, summary SummaryData, filename string, content []byte) error {
	if os.Getenv("MAILERSEND_API_KEY") == "" {
		return fmt.Errorf("MAILERSEND_API_KEY is not configured")
	}
	if os.Getenv("MAILERSEND_FROM_EMAIL") == "" {
		return fmt.Errorf("MAILERSEND_FROM_EMAIL is not configured")
	}

	congregationName, _ := congregation.Get("name").(string)
	htmlBody, textBody, err := renderEmail("report.html", ReportTemplateData{
		emailChrome: reportChrome(congregationName, period, summary),
		FileName:    filename,
		Summary:     summary,
	})
	if err != nil {
		return err
	}

	attachment := mailersend.Attachment{Filename: filename, Content: base64.StdEncoding.EncodeToString(content)}
	subject := reportSubject(congregationName, period, summary)
	if err := sendEmailWithRetry(func() error {
		return deliver(recipients, subject, htmlBody, textBody, attachment)
	}); err != nil {
		return fmt.Errorf("send report for %s: %w", congregation.Get("code"), err)
	}
	log.Printf("Report for %s handed to the mailer (%d recipients)", congregation.Get("code"), len(recipients))
	return nil
}
