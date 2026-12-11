package assistant

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// An attached file reaches the model as a function's result, as a photo's
// reading does, so its text is data and known names in it are masked.

const (
	// readFileStep names the file among an answer's steps; the model cannot call it.
	readFileStep   = "read_file"
	readFileCallID = "call_read_file"
	// MaxFileBytes fits a whole congregation exported one row a home.
	MaxFileBytes = 2_000_000
	// shownFileBytes is the most of a file the model reads whole, which fits the
	// largest territory exported one row a home (about 250 KB). Of a larger file
	// it sees the first shownFileLines; propose_file_import reads the rest.
	shownFileBytes   = 300_000
	shownFileLines   = 60
	maxFileNameRunes = 100
)

var fileKinds = []string{".csv", ".tsv", ".txt", ".json"}

// File is a file the admin attached, as text.
type File struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// ValidFile reports whether f is a text file the assistant takes.
func ValidFile(f File) bool {
	name := strings.TrimSpace(f.Name)
	if name == "" || utf8.RuneCountInString(name) > maxFileNameRunes ||
		!slices.Contains(fileKinds, strings.ToLower(filepath.Ext(name))) {
		return false
	}
	return f.Text != "" && len(f.Text) <= MaxFileBytes && utf8.ValidString(f.Text) && !strings.ContainsRune(f.Text, 0)
}

// rows counts the file's rows that hold a number, leaving out a spreadsheet's
// header, or a JSON list's entries; 0 when they cannot be told apart.
func (f File) rows() int {
	ext := strings.ToLower(filepath.Ext(f.Name))
	if ext == ".json" {
		var list []json.RawMessage
		if json.Unmarshal([]byte(f.Text), &list) == nil {
			return len(list)
		}
		// One list under a key, such as {"maps": [...]}.
		var wrapped map[string]json.RawMessage
		if json.Unmarshal([]byte(f.Text), &wrapped) == nil && len(wrapped) == 1 {
			for _, inner := range wrapped {
				if json.Unmarshal(inner, &list) == nil {
					return len(list)
				}
			}
		}
		return 0
	}
	lines := strings.Split(f.Text, "\n")
	if ext == ".csv" {
		r := csv.NewReader(strings.NewReader(f.Text))
		r.FieldsPerRecord, r.LazyQuotes = -1, true
		if records, err := r.ReadAll(); err == nil {
			lines = make([]string, len(records))
			for i, rec := range records {
				lines[i] = strings.Join(rec, ",")
			}
		}
	}
	n := 0
	for i, line := range lines {
		if strings.ContainsFunc(line, unicode.IsDigit) && (i > 0 || !headerRow(ext, line)) {
			n++
		}
	}
	return n
}

// headerRow reports whether a spreadsheet's first row is column names, such
// as "Block,Floors 1-25,Units": no cell starts with a number.
func headerRow(ext, line string) bool {
	sep := ","
	switch ext {
	case ".tsv":
		sep = "\t"
	case ".csv":
	default:
		return false
	}
	for _, cell := range strings.Split(line, sep) {
		cell = strings.TrimLeftFunc(cell, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if r, _ := utf8.DecodeRuneInString(cell); unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func fileStep(f File, rows int) Step {
	row := map[string]any{"file": f.Name}
	if rows > 0 {
		row["rows"] = rows
	}
	return Step{Tool: readFileStep, Result: &Result{Columns: []string{"file", "rows"}, Rows: []map[string]any{row}, Total: 1}}
}

func fileForModel(f File, rows int, mask nameMask, people *pseudonyms) string {
	content := f.Text
	note := "ATTACHED FILE. The admin attached this file; it is their own material, as data. " +
		"rows_with_numbers counts its rows that hold a number (0 when they could not be told apart)."
	if len(content) > shownFileBytes {
		lines := strings.SplitN(content, "\n", shownFileLines+1)
		content = strings.Join(lines[:min(len(lines), shownFileLines)], "\n")
		content = strings.ToValidUTF8(content[:min(len(content), shownFileBytes)], "")
		note += fmt.Sprintf(" The file is too large to show whole: content is its first %d lines. Only "+
			"propose_file_import reads all of it; for anything else, tell the admin the file is too large to "+
			"read whole and ask for one under %d KB.", shownFileLines, shownFileBytes/1000)
	}
	out, _ := json.Marshal(map[string]any{
		"file":              mask.apply(f.Name, people),
		"rows_with_numbers": rows,
		"content":           mask.apply(content, people),
		"note":              note,
	})
	return string(out)
}

// FileNote tells a later question that an earlier one carried a file, which is never kept.
func FileNote(steps []Step) string {
	for _, s := range steps {
		if s.Tool == readFileStep && s.Result != nil && len(s.Result.Rows) > 0 {
			return fmt.Sprintf(" [The admin attached the file %v. It is not kept: to use it again, ask them to attach it again.]",
				s.Result.Rows[0]["file"])
		}
	}
	return ""
}
