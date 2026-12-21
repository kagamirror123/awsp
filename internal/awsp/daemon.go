package awsp

import (
	"errors"
	"fmt"
	"slices"

	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// ErrCredentialDaemon は SSO のトークンを AWS Credential Daemon が持つため awsp が扱わないことを表す(D42)
// 判定は awsconfig.SSOSession.Daemon に一本化している
var ErrCredentialDaemon = errors.New("この sso-session のトークンは AWS Credential Daemon が持っています")

// daemonLoginError は daemon が持つ sso-session へのログインを断り AWS CLI でのログインを案内する
// awsp のログインはトークンを ~/.aws/sso/cache に書くので 利用者が daemon に預けた選択を崩してしまう
func daemonLoginError(session awsconfig.SSOSession, profile string) error {
	return fmt.Errorf(
		"%w: awsp はトークンをファイルに保存するためログインしません: AWS CLI で '%s' を実行してください",
		ErrCredentialDaemon, awsCLILoginCommand(session, profile),
	)
}

// awsCLILoginCommand は daemon に預けたセッションへ AWS CLI でログインするコマンドを返す
func awsCLILoginCommand(session awsconfig.SSOSession, profile string) string {
	switch {
	case profile != "":
		return "aws sso login --profile " + profile
	case session.Name != "":
		return "aws sso login --sso-session " + session.Name
	default:
		return "aws sso login"
	}
}

// DaemonIdentityError は profile が daemon の持つ sso-session を使うとき SDK での identity 確認を断るエラーを返す
// AWS SDK for Go は credential_daemon を読めず credential_process より sso_session を先に使うため
// SDK で確かめると ~/.aws/sso/cache に残った古いトークンで答えるか 失効と誤って判断してしまう
// daemon を使わない profile や SSO を使わない profile では nil を返す
func DaemonIdentityError(cfg awsconfig.Config, profile string) error {
	if _, source := daemonSession(cfg, profile); source != "" {
		return fmt.Errorf("%w。確認には 'aws sts get-caller-identity --profile %s' を使ってください", ErrCredentialDaemon, profile)
	}
	return nil
}

// daemonSession は source_profile をたどり、ログインが必要な認証元を返す。
// 循環参照は SDK がエラーにするため、ここではプロファイル数を上限にする。
func daemonSession(cfg awsconfig.Config, profile string) (awsconfig.SSOSession, string) {
	for range cfg.Profiles {
		i := slices.IndexFunc(cfg.Profiles, func(p awsconfig.Profile) bool { return p.Name == profile })
		if i < 0 {
			break
		}
		p := cfg.Profiles[i]
		if session, ok := awsconfig.ResolveSession(p, cfg.Sessions); ok && session.Daemon {
			return session, p.Name
		}
		if p.SourceProfile == "" {
			break
		}
		profile = p.SourceProfile
	}
	return awsconfig.SSOSession{}, ""
}
