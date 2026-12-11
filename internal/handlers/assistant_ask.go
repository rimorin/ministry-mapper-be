package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ministry-mapper/internal/assistant"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

const (
	// Room for a pasted arrangement: a dozen maps with the people on each.
	maxAssistantQuestionLength = 1000
	// assistantDailyCap bounds model spend per congregation per rolling day.
	assistantDailyCap = 300
	// assistantUserDailyCap keeps one person from using up the congregation's day.
	assistantUserDailyCap = 100
	// maxQuestionsAtOnce bounds how many of one person's questions run together.
	// The panel asks one at a time; without this, questions sent together would
	// all pass the daily caps, which count only questions already logged.
	maxQuestionsAtOnce = 2
	assistantTimeout   = 90 * time.Second
	// assistantAttachedTimeout leaves time to read photos or to write a card of
	// many maps from a file.
	assistantAttachedTimeout = 180 * time.Second
	// maxLoggedAnswerRunes fits the answer field of assistant_questions.
	maxLoggedAnswerRunes = 5000
)

// AssistantKeepalive is how often a "ping" event goes out, as Cloudflare drops
// a connection silent for about 100 s. A variable so tests can shorten it.
var AssistantKeepalive = 20 * time.Second

type assistantAskRequest struct {
	Congregation string            `json:"congregation"`
	Question     string            `json:"question"`
	Locale       string            `json:"locale"`
	People       map[string]string `json:"people"`
	// MemberLinks says links can be given to members' accounts here: the
	// publisher role is switched on for the congregation in the app.
	MemberLinks bool `json:"memberLinks"`
	// Conversation is the id the panel gave this conversation when it started,
	// so even a question that fails or is stopped lands in it. One that is
	// someone else's, or not an id, starts a new conversation instead. The
	// earlier turns the model is shown are read from this conversation's log,
	// never taken from the request.
	Conversation string `json:"conversation"`
	// Images are photos to read, as data URLs the panel has already made smaller.
	Images []string `json:"images"`
	// Image is the one photo panels sent before Images; it can go once no open
	// page predates them.
	Image string `json:"image"`
	// File is a text file to read, such as a CSV.
	File *assistant.File `json:"file"`
	// Location is the admin's position, sent only after they chose to share it.
	Location *struct {
		Lat float64 `json:"lat"`
		Lng float64 `json:"lng"`
	} `json:"location"`
	// View is the territory and map the admin has open, by id, when they let
	// the assistant use it. Checked against the congregation before use.
	View *struct {
		Territory string `json:"territory"`
		Map       string `json:"map"`
	} `json:"view"`
}

// assistantEvent is one line of the streamed answer. Type comes first so each
// line reads clearly in a network inspector.
type assistantEvent struct {
	Type     string              `json:"type"`
	Step     *assistant.Step     `json:"step,omitempty"`
	Response *assistant.Response `json:"response,omitempty"`
	Message  string              `json:"message,omitempty"`
	Text     string              `json:"text,omitempty"`
}

// HandleAssistantAsk answers a question about the asker's congregation. Every
// role may ask; the asker's role, read here and never from the request,
// decides which functions the assistant may use (assistant/policy.go). Changes
// are only prepared: the asker confirms them through the screens' own calls.
func HandleAssistantAsk(c *core.RequestEvent, app core.App, enabled func(userID, congregationID string) bool) error {
	var req assistantAskRequest
	if err := c.BindBody(&req); err != nil {
		return apis.NewBadRequestError("Invalid request body", nil)
	}
	req.Question = strings.TrimSpace(req.Question)
	if req.Congregation == "" {
		return apis.NewBadRequestError("congregation is required", nil)
	}
	if req.Question == "" {
		return apis.NewBadRequestError("question is required", nil)
	}
	if utf8.RuneCountInString(req.Question) > maxAssistantQuestionLength {
		return apis.NewBadRequestError("question is too long", nil)
	}

	if req.Image != "" {
		req.Images = append([]string{req.Image}, req.Images...)
	}
	if len(req.Images) > assistant.MaxImages {
		return apis.NewBadRequestError(fmt.Sprintf("at most %d photos", assistant.MaxImages), nil)
	}
	for _, image := range req.Images {
		if !assistant.ValidImage(image) {
			return apis.NewBadRequestError("image must be a JPEG, PNG or WebP within the size limit", nil)
		}
	}
	if req.File != nil && (len(req.Images) > 0 || !assistant.ValidFile(*req.File)) {
		return apis.NewBadRequestError("file must be one CSV, TSV, TXT or JSON text file within the size limit, without a photo", nil)
	}

	var origin *assistant.Location
	if req.Location != nil {
		if req.Location.Lat < -90 || req.Location.Lat > 90 || req.Location.Lng < -180 || req.Location.Lng > 180 {
			return apis.NewBadRequestError("location is out of range", nil)
		}
		origin = &assistant.Location{Lat: req.Location.Lat, Lng: req.Location.Lng}
	}

	role, err := assistantRole(app, c.Auth.Id, req.Congregation)
	if err != nil {
		return newServerError(err)
	}
	if role == "" {
		return apis.NewForbiddenError("Congregation access required", nil)
	}
	if !enabled(c.Auth.Id, req.Congregation) {
		return apis.NewForbiddenError("The assistant is not enabled for this congregation", nil)
	}
	chat := assistant.NewResponder()
	if chat == nil {
		return apis.NewApiError(http.StatusServiceUnavailable, "The assistant is not configured", nil)
	}

	if !beginQuestion(c.Auth.Id) {
		return apis.NewTooManyRequestsError("Wait for your earlier question to finish", nil)
	}
	defer endQuestion(c.Auth.Id)

	var asked, askedByUser int
	since, _ := types.ParseDateTime(time.Now().Add(-24 * time.Hour))
	err = app.DB().NewQuery(`SELECT COALESCE(SUM(`+questionWeight+`), 0),
		       COALESCE(SUM((user = {:user}) * `+questionWeight+`), 0) FROM assistant_questions
		WHERE congregation = {:congregation} AND created >= {:since}`).
		Bind(dbx.Params{"congregation": req.Congregation, "user": c.Auth.Id, "since": since.String()}).Row(&asked, &askedByUser)
	if err != nil {
		return newServerError(err)
	}
	// What this question will count, as questionWeight counts it once logged.
	weight := 1 + len(req.Images)
	if req.File != nil {
		weight++
	}
	if asked+weight > assistantDailyCap {
		return apis.NewTooManyRequestsError("Your congregation has reached today's question limit", nil)
	}
	if askedByUser+weight > assistantUserDailyCap {
		return apis.NewTooManyRequestsError("You have reached today's question limit", nil)
	}
	history, err := loggedHistory(app, req.Conversation, c.Auth.Id, req.Congregation, req.Locale)
	if err != nil {
		return newServerError(err)
	}

	congregation, err := app.FindRecordById("congregations", req.Congregation)
	if err != nil {
		return newServerError(err)
	}
	location, err := time.LoadLocation(congregation.GetString("timezone"))
	if err != nil {
		location = time.UTC
	}

	// The answer streams as newline-delimited JSON: a "step" event as each query
	// function finishes, "delta" events as the answer is written ("reset"
	// withdraws them), then one "done" event with the full response, which
	// replaces the streamed text; "ping" events keep a quiet stream open. Every
	// refusal above is a plain JSON error, sent before the stream starts.
	c.Response.Header().Set("Content-Type", "application/x-ndjson")
	c.Response.Header().Set("Cache-Control", "no-cache")
	c.Response.Header().Set("X-Accel-Buffering", "no") // keep proxies from holding events back
	c.Response.WriteHeader(http.StatusOK)
	var writing sync.Mutex
	send := func(event assistantEvent) {
		line, err := json.Marshal(event)
		if err != nil {
			log.Printf("assistant: encode event: %v", err)
			return
		}
		writing.Lock()
		defer writing.Unlock()
		_, _ = c.Response.Write(append(line, '\n'))
		_ = c.Flush()
	}
	// Waited for before returning, so no ping is written after the response.
	answered, stopped := make(chan struct{}), make(chan struct{})
	defer func() {
		close(answered)
		<-stopped
	}()
	go func() {
		defer close(stopped)
		tick := time.NewTicker(AssistantKeepalive)
		defer tick.Stop()
		for {
			select {
			case <-answered:
				return
			case <-tick.C:
				send(assistantEvent{Type: "ping"})
			}
		}
	}()

	timeout := assistantTimeout
	if req.File != nil || len(req.Images) > 0 {
		timeout = assistantAttachedTimeout
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	scope := assistant.Scope{App: app, CongregationID: req.Congregation, Location: location, Now: time.Now(),
		Locale: req.Locale, Origin: origin, UserID: c.Auth.Id, Role: role, MemberLinks: req.MemberLinks}
	if req.View != nil {
		scope.View = assistant.ResolveView(scope, req.View.Territory, req.View.Map)
	}
	resp, err := assistant.Ask(ctx, chat, scope,
		assistant.Request{
			Question: req.Question, History: history, People: req.People, Images: req.Images, File: req.File,
			OnStep:  func(step assistant.Step) { send(assistantEvent{Type: "step", Step: &step}) },
			OnText:  func(text string) { send(assistantEvent{Type: "delta", Text: text}) },
			OnReset: func() { send(assistantEvent{Type: "reset"}) },
		})
	entry := loggedQuestion{
		congregation: req.Congregation, user: c.Auth.Id, conversation: req.Conversation,
		question: req.Question, view: loggedViewOf(req, scope.View),
	}
	if errors.Is(err, context.Canceled) {
		// The admin pressed Stop or closed the page: nobody is left to answer,
		// but the question stays in the conversation. A timeout is
		// context.DeadlineExceeded and still reported.
		entry.status = "stopped"
		logAssistantQuestion(app, entry, resp)
		return nil
	}
	if err != nil {
		entry.status = "failed"
		logAssistantQuestion(app, entry, resp)
		send(assistantEvent{Type: "error", Message: "The assistant could not answer. Please try again."})
		// Returned for Sentry; PocketBase writes nothing once the stream has started.
		return newServerError(err)
	}

	resp.ConversationID, resp.QuestionID = logAssistantQuestion(app, entry, resp)
	send(assistantEvent{Type: "done", Response: &resp})
	return nil
}

// questionWeight is what a logged question counts toward the daily caps: each
// photo makes a model call of its own and a file sends a whole file, so each
// counts once more. 12 is the length of "read_image", quotes included.
const questionWeight = `(1 + (length(COALESCE(tools, '')) - length(replace(COALESCE(tools, ''), '"read_image"', ''))) / 12` +
	` + (COALESCE(tools, '') LIKE '%"read_file"%'))`

// questionsRunning counts each person's questions still being answered.
var questionsRunning = struct {
	sync.Mutex
	byUser map[string]int
}{byUser: map[string]int{}}

// beginQuestion reports whether the user may start another question now.
func beginQuestion(userID string) bool {
	questionsRunning.Lock()
	defer questionsRunning.Unlock()
	if questionsRunning.byUser[userID] >= maxQuestionsAtOnce {
		return false
	}
	questionsRunning.byUser[userID]++
	return true
}

func endQuestion(userID string) {
	questionsRunning.Lock()
	defer questionsRunning.Unlock()
	if questionsRunning.byUser[userID]--; questionsRunning.byUser[userID] <= 0 {
		delete(questionsRunning.byUser, userID)
	}
}

// loggedHistory is the earlier turns of the asker's conversation, oldest
// first, as the log holds them: the answers the model really gave (people as
// tokens) and what became of their cards. Reading them here rather than from
// the request means nobody can put words or figures in the model's mouth.
// Questions that failed, were stopped or had their answer dropped are left out.
func loggedHistory(app core.App, conversationID, userID, congregationID, locale string) ([]assistant.Turn, error) {
	conversation, _, err := askerConversation(app, conversationID, userID, congregationID)
	if err != nil || conversation == nil {
		return nil, err
	}
	var rows []struct {
		Question string `db:"question"`
		Answer   string `db:"answer"`
		Cards    string `db:"cards"`
		Steps    string `db:"steps"`
	}
	err = app.DB().NewQuery(`SELECT question, answer, COALESCE(cards, '') AS cards, COALESCE(steps, '') AS steps
		FROM assistant_questions
		WHERE conversation = {:conversation} AND COALESCE(status, '') = '' AND COALESCE(answer, '') != ''
		ORDER BY created DESC, id DESC LIMIT {:limit}`).
		Bind(dbx.Params{"conversation": conversation.Id, "limit": assistant.MaxHistory}).All(&rows)
	if err != nil {
		return nil, err
	}
	turns := make([]assistant.Turn, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		answer := rows[i].Answer
		var cards []assistant.Card
		_ = json.Unmarshal([]byte(rows[i].Cards), &cards) // a question without cards has none
		for _, card := range cards {
			if note := card.Note(locale); note != "" {
				answer += " " + note
			}
		}
		// The photo and file are never kept, so a follow-up gets their notes.
		var steps []assistant.Step
		_ = json.Unmarshal([]byte(rows[i].Steps), &steps)
		turns = append(turns, assistant.Turn{Question: rows[i].Question,
			Attached: assistant.PhotoNote(steps) + assistant.FileNote(steps), Answer: answer})
	}
	return turns, nil
}

// loggedView is the place the admin had open, as history shows it again and as
// a retry from history sends it back: the ids and what they are called.
type loggedView struct {
	TerritoryID   string `json:"territoryId"`
	TerritoryCode string `json:"territoryCode"`
	TerritoryName string `json:"territoryName,omitempty"`
	MapID         string `json:"mapId,omitempty"`
	MapName       string `json:"mapName,omitempty"`
}

// loggedViewOf is the place the question was asked about, or nil when none was
// open or it did not check out.
func loggedViewOf(req assistantAskRequest, view *assistant.View) *loggedView {
	if view == nil {
		return nil
	}
	logged := &loggedView{TerritoryID: req.View.Territory, TerritoryCode: view.TerritoryCode, TerritoryName: view.TerritoryName}
	if view.MapName != "" {
		logged.MapID, logged.MapName = req.View.Map, view.MapName
	}
	return logged
}

// loggedQuestion is what is known of a question before its answer.
type loggedQuestion struct {
	congregation, user, conversation, question string
	// status is "" when answered, or failed or stopped.
	status string
	view   *loggedView
}

// assistantRole is the user's role in the congregation, or "" without one.
func assistantRole(app core.App, userID, congregationID string) (string, error) {
	var role string
	err := app.DB().NewQuery(`SELECT role FROM roles WHERE user = {:user} AND congregation = {:congregation}
		AND role IN ` + staffRoleSQL + ` LIMIT 1`).
		Bind(dbx.Params{"user": userID, "congregation": congregationID}).Row(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// logAssistantQuestion records the question with everything its answer showed,
// so history can bring it back whole: the answer as the model wrote it (people
// as tokens), the lookups and the rows they found, the change cards, the place
// open and whether it failed or was stopped. It goes in the asker's
// conversation: the one with the panel's id, created if new, or a new one when
// that id is someone else's. It returns the conversation's and the question's
// ids. A failure is logged, not returned: the admin already has their answer.
func logAssistantQuestion(app core.App, asked loggedQuestion, resp assistant.Response) (string, string) {
	collection, err := app.FindCachedCollectionByNameOrId("assistant_questions")
	if err != nil {
		log.Printf("assistant: find assistant_questions: %v", err)
		return "", ""
	}
	conversation, taken, err := askerConversation(app, asked.conversation, asked.user, asked.congregation)
	if err != nil {
		log.Printf("assistant: find conversation: %v", err)
		return "", ""
	}
	if conversation == nil {
		conversations, err := app.FindCachedCollectionByNameOrId("assistant_conversations")
		if err != nil {
			log.Printf("assistant: find assistant_conversations: %v", err)
			return "", ""
		}
		conversation = core.NewRecord(conversations)
		// The panel's id when it is new, so the panel and history agree.
		if !taken && recordIDPattern.MatchString(asked.conversation) {
			conversation.Id = asked.conversation
		}
		conversation.Set("congregation", asked.congregation)
		conversation.Set("user", asked.user)
	}
	conversation.Set("last_question", types.NowDateTime())
	if err := app.Save(conversation); err != nil {
		log.Printf("assistant: save conversation: %v", err)
		return "", ""
	}
	tools := make([]string, 0, len(resp.Steps))
	for _, s := range resp.Steps {
		tools = append(tools, s.Tool)
	}
	record := core.NewRecord(collection)
	record.Set("congregation", asked.congregation)
	record.Set("user", asked.user)
	record.Set("conversation", conversation.Id)
	record.Set("question", asked.question)
	record.Set("tools", tools)
	record.Set("answered", resp.Answered)
	record.Set("needs_detail", resp.NeedsDetail)
	record.Set("answer", clipRunes(resp.Context, maxLoggedAnswerRunes))
	record.Set("cards", assistant.Cards(resp.Proposals))
	record.Set("steps", stepsForLog(resp.Steps))
	record.Set("status", asked.status)
	if asked.view != nil {
		record.Set("view", asked.view)
	}
	record.Set("prompt_tokens", resp.PromptTokens)
	record.Set("completion_tokens", resp.CompletionTokens)
	if err := app.Save(record); err != nil {
		log.Printf("assistant: log question: %v", err)
		return conversation.Id, ""
	}
	return conversation.Id, record.Id
}

// maxLoggedSteps bounds the lookups kept with a question, well under the steps
// field's 2 MB limit, as a conversation sends them all whenever it is opened;
// past it, each lookup keeps its first rows only.
const (
	maxLoggedSteps  = 200_000
	trimmedStepRows = 25
)

// stepsForLog is the lookups as the admin saw them, rows and names included,
// trimmed to their first rows when they would be too large to keep.
func stepsForLog(steps []assistant.Step) []assistant.Step {
	if raw, _ := json.Marshal(steps); len(raw) <= maxLoggedSteps {
		return steps
	}
	trimmed := make([]assistant.Step, len(steps))
	for i, step := range steps {
		trimmed[i] = step
		if step.Result != nil && len(step.Result.Rows) > trimmedStepRows {
			result := *step.Result
			result.Rows = result.Rows[:trimmedStepRows]
			trimmed[i].Result = &result
		}
	}
	return trimmed
}

// askerConversation is the user's conversation with this id in the
// congregation, or nil when there is none: no id, deleted, or someone else's.
// taken says the id belongs to someone else's conversation.
func askerConversation(app core.App, id, userID, congregationID string) (conversation *core.Record, taken bool, err error) {
	if id == "" {
		return nil, false, nil
	}
	conversation, err = app.FindRecordById("assistant_conversations", id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if conversation.GetString("user") != userID || conversation.GetString("congregation") != congregationID {
		return nil, true, nil
	}
	return conversation, false, nil
}

// clipRunes cuts text to at most max characters.
func clipRunes(text string, max int) string {
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	return string([]rune(text)[:max])
}
