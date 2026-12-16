package commands

import (
	"fmt"

	"ministry-mapper/internal/audit"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"
)

// An address pin equal to its own map's point, to every decimal, was copied by
// the old map picker, which opened on the map's point and saved it without a
// tap. The front end already shows these as no pin (isOwnPin); clearing them
// stops them turning into real-looking pins if the map's point ever moves.
const copiedPins = `
	SELECT a.id, a.congregation FROM addresses a JOIN maps m ON m.id = a.map
	WHERE json_type(a.coordinates) = 'object'
	  AND json_type(m.coordinates) = 'object'
	  AND json_extract(a.coordinates, '$.lat') = json_extract(m.coordinates, '$.lat')
	  AND json_extract(a.coordinates, '$.lng') = json_extract(m.coordinates, '$.lng')`

// NewClearCopiedPins builds the `clear-copied-pins` console command.
func NewClearCopiedPins(app core.App) *cobra.Command {
	var apply bool

	command := &cobra.Command{
		Use:   "clear-copied-pins",
		Short: "Clear address pins copied from their map's point",
		Long: "Counts address pins that equal their own map's point exactly and, with\n" +
			"--apply, clears them. Runs as a dry run unless --apply is passed.",
		RunE: func(_ *cobra.Command, _ []string) error {
			_, err := runClearCopiedPins(app, apply)
			return err
		},
	}

	command.Flags().BoolVar(&apply, "apply", false, "clear the pins (default is a dry run)")

	return command
}

func runClearCopiedPins(app core.App, apply bool) (int64, error) {
	var count int64
	// One transaction, so the audit rows count exactly what the UPDATE clears.
	err := app.RunInTransaction(func(txApp core.App) error {
		var rows []struct {
			Congregation string `db:"congregation"`
			N            int64  `db:"n"`
		}
		if err := txApp.DB().NewQuery(`
			SELECT congregation, COUNT(*) AS n FROM (` + copiedPins + `)
			GROUP BY congregation ORDER BY n DESC
		`).All(&rows); err != nil {
			return err
		}

		for _, r := range rows {
			fmt.Printf("  %-15s %d\n", r.Congregation, r.N)
			count += r.N
		}
		fmt.Printf("%d copied pin(s) in %d congregation(s).\n", count, len(rows))

		if !apply {
			fmt.Println("Dry run - nothing written. Re-run with --apply to clear them.")
			return nil
		}

		// Raw SQL, not the record API: this is not a user edit, so it must not
		// touch `updated`/`updated_by`, log activity or broadcast realtime events.
		result, err := txApp.DB().NewQuery(
			`UPDATE addresses SET coordinates = NULL WHERE id IN (SELECT id FROM (` + copiedPins + `))`,
		).Execute()
		if err != nil {
			return err
		}
		if count, err = result.RowsAffected(); err != nil {
			return err
		}
		for _, r := range rows {
			if err := audit.WriteSystem(txApp, audit.Entry{
				Action:       "address.pins_clear",
				Collection:   "addresses",
				Congregation: r.Congregation,
				Summary:      fmt.Sprintf("Cleared %d address pins copied from their map's point", r.N),
			}); err != nil {
				return err
			}
		}
		fmt.Printf("Cleared %d pin(s).\n", count)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
