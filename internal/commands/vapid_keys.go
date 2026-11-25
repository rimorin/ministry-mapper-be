package commands

import (
	"fmt"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/spf13/cobra"
)

// NewVAPIDKeys builds the `vapid-keys` console command, which prints a new
// key pair for the VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY settings.
func NewVAPIDKeys() *cobra.Command {
	return &cobra.Command{
		Use:   "vapid-keys",
		Short: "Generate a key pair for web push notifications",
		RunE: func(_ *cobra.Command, _ []string) error {
			private, public, err := webpush.GenerateVAPIDKeys()
			if err != nil {
				return err
			}
			fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", public, private)
			return nil
		},
	}
}
