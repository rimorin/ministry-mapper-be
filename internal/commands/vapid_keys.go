package commands

import (
	"fmt"

	"ministry-mapper/internal/push"

	"github.com/spf13/cobra"
)

// NewVAPIDKeys builds the `vapid-keys` console command, which prints a new
// VAPID_PRIVATE_KEY setting. The public key is derived from it.
func NewVAPIDKeys() *cobra.Command {
	return &cobra.Command{
		Use:   "vapid-keys",
		Short: "Generate the signing key for web push notifications",
		RunE: func(_ *cobra.Command, _ []string) error {
			key, err := push.GenerateKey()
			if err != nil {
				return err
			}
			fmt.Printf("VAPID_PRIVATE_KEY=%s\n", key)
			return nil
		},
	}
}
