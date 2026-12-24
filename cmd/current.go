package cmd

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsp"
	"github.com/kagamirror123/awsp/internal/ui"
	"github.com/spf13/cobra"
)

func newCurrentCmd() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:          "current",
		Short:        "現在の AWS_PROFILE の caller identity を表示",
		Example:      "  awsp current\n  awsp current --json",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			profile, source, err := resolveCurrentProfile()
			if err != nil {
				return err
			}
			cfg, err := ensureKnownProfile(cmd.Context(), profile, source)
			if err != nil {
				return err
			}

			client := awscli.NewClient()
			login := newLoginFunc(client, ui.NewWriter(cmd.ErrOrStderr()))
			identity, err := awsp.EnsureIdentity(cmd.Context(), cfg, client, login, profile)
			if err != nil {
				return fmt.Errorf("現在の identity を取得できません: %w", err)
			}

			if jsonOutput {
				report := awsp.CurrentReport{
					SchemaVersion: 1,
					GeneratedAt:   time.Now(),
					ConfigFile:    cfg.Path,
					Source:        source,
					Identity:      identity,
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
			}

			out := ui.NewWriter(cmd.OutOrStdout())
			_, _ = fmt.Fprintln(out)
			_, _ = fmt.Fprintln(out, renderCurrentCard(identity, source, ui.TerminalWidth(out)))
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "出力を JSON 形式にする")
	return cmd
}

// renderCurrentCard は current / whoami のカードを描画する ARN も載せ 収まらない端末では枠を外す(D33)
func renderCurrentCard(identity awscli.Identity, source string, maxWidth int) string {
	return ui.RenderCard("🪪 Current AWS Identity", []string{
		fmt.Sprintf("🔐 Profile : %s", identity.Profile),
		fmt.Sprintf("📍 Source  : %s", source),
		fmt.Sprintf("🧾 Account : %s", identity.Account),
		fmt.Sprintf("👤 UserId  : %s", identity.UserID),
		fmt.Sprintf("🌍 ARN     : %s", identity.ARN),
	}, maxWidth)
}
