package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kagamirror123/awsp/internal/awsp"
)

func newInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "init",
		Short:   "シェル連携スクリプトを出力(zsh / bash / fish)",
		Example: "  eval \"$(awsp init zsh)\"\n  eval \"$(awsp init bash)\"\n  awsp init fish | source",
	}

	cmd.AddCommand(newInitShellCmd("zsh"))
	cmd.AddCommand(newInitShellCmd("bash"))
	cmd.AddCommand(newInitShellCmd("fish"))
	return cmd
}

// newInitShellCmd はシェル名ごとの init サブコマンドを作る
func newInitShellCmd(shell string) *cobra.Command {
	return &cobra.Command{
		Use:                   shell,
		Short:                 fmt.Sprintf("連携関数を出力 (%s 用)", shell),
		Args:                  cobra.NoArgs,
		DisableFlagsInUseLine: true,
		SilenceUsage:          true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			binary, subcommands := executablePath(), passthroughSubcommands(cmd.Root())
			script := renderPosixInitScript(shell, binary, subcommands)
			if shell == "fish" {
				script = renderFishInitScript(binary, subcommands)
			}
			_, err := io.WriteString(cmd.OutOrStdout(), script)
			return err
		},
	}
}

// executablePath は関数に埋め込む自分自身の絶対パスを返す(PATH の変化に影響されないため)
func executablePath() string {
	if path, err := os.Executable(); err == nil && path != "" {
		return path
	}
	return "awsp"
}

// passthroughSubcommands は親シェルの関数がそのままバイナリへ渡すサブコマンド名を返す
// Cobra の補完スクリプトが呼ぶ隠しコマンド(D29)も含める
// これを素通ししないと 関数が profile 切り替えと誤解して --shell を付けてしまう
func passthroughSubcommands(root *cobra.Command) []string {
	names := []string{cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd}
	for _, command := range root.Commands() {
		names = append(names, command.Name())
	}
	return names
}

// renderPosixInitScript は親シェルへ反映するための bash / zsh 共通の関数を生成する(D24)
func renderPosixInitScript(shell, binary string, subcommands []string) string {
	return fmt.Sprintf(`# awsp %[2]s integration
awsp() {
  local _arg
  for _arg in "$@"; do
    if [[ "$_arg" == "--shell" || "$_arg" == --shell=* ]]; then
      %[1]s "$@"
      return $?
    fi
  done

  case "$1" in
    %[3]s)
      %[1]s "$@"
      return $?
      ;;
  esac

  if [[ "$1" == -* ]]; then
    %[1]s "$@"
    return $?
  fi

  local _awsp_exports
  _awsp_exports="$(%[1]s "$@" --shell)"
  local _status=$?
  if [[ $_status -ne 0 ]]; then
    return $_status
  fi

  eval "$_awsp_exports"

  if [[ -n "${AWS_PROFILE:-}" ]]; then
    echo "✅ Set AWS_PROFILE=${AWS_PROFILE}"
  else
    echo "🧹 AWS_PROFILE を解除しました"
  fi
}
`, awsp.ShellSyntaxPOSIX.Quote(binary), shell, strings.Join(subcommands, "|"))
}

// renderFishInitScript は親シェルへ反映するための fish 関数を生成する(D24)
// --shell=fish の出力は行ごとに ; で終わるため リストを eval で連結してもコマンド境界が残る
func renderFishInitScript(binary string, subcommands []string) string {
	return fmt.Sprintf(`# awsp fish integration
function awsp --description 'AWS profile switcher'
    for _arg in $argv
        if string match -q -r -- '^--shell(=.*)?$' "$_arg"
            %[1]s $argv
            return $status
        end
    end

    switch "$argv[1]"
        case %[2]s
            %[1]s $argv
            return $status
    end

    if string match -q -- '-*' "$argv[1]"
        %[1]s $argv
        return $status
    end

    set -l _awsp_exports (%[1]s $argv --shell=fish)
    set -l _status $status
    if test $_status -ne 0
        return $_status
    end

    eval $_awsp_exports

    if set -q AWS_PROFILE
        echo "✅ Set AWS_PROFILE=$AWS_PROFILE"
    else
        echo "🧹 AWS_PROFILE を解除しました"
    end
end
`, awsp.ShellSyntaxFish.Quote(binary), strings.Join(subcommands, " "))
}
