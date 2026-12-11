package commands

import (
	"fmt"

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
	var rows []struct {
		Congregation string `db:"congregation"`
		N            int64  `db:"n"`
	}
	if err := app.DB().NewQuery(`
		SELECT congregation, COUNT(*) AS n FROM (` + copiedPins + `)
		GROUP BY congregation ORDER BY n DESC
	`).All(&rows); err != nil {
		return 0, err
	}

	var total int64
	for _, r := range rows {
		fmt.Printf("  %-15s %d\n", r.Congregation, r.N)
		total += r.N
	}
	fmt.Printf("%d copied pin(s) in %d congregation(s).\n", total, len(rows))

	if !apply {
		fmt.Println("Dry run - nothing written. Re-run with --apply to clear them.")
		return total, nil
	}

	// Raw SQL, not the record API: this is not a user edit, so it must not
	// touch `updated`/`updated_by`, log activity or broadcast realtime events.
	result, err := app.DB().NewQuery(
		`UPDATE addresses SET coordinates = NULL WHERE id IN (SELECT id FROM (` + copiedPins + `))`,
	).Execute()
	if err != nil {
		return 0, err
	}
	cleared, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	fmt.Printf("Cleared %d pin(s).\n", cleared)

	return cleared, nil
}
