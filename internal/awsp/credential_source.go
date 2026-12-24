package awsp

import (
	"fmt"
	"strings"

	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// credentialSource は profile の認証情報のおおもと source_profile をたどった先の profile を指す
// ログインと失効したときの案内は role を引き受ける側ではなくこの profile に対して行う
type credentialSource struct {
	awsconfig.Profile
	// session は認証情報を得る SSO のセッション SSO を使わなければ nil
	session *awsconfig.SSOSession
}

// resolveCredentialSource は source_profile をたどって認証情報のおおもとを決める
// 循環していれば SDK と同じく 2 度目に出た profile 自身の認証情報を使う
// config に無い名前(~/.aws/credentials だけの profile など)は名前だけを持たせて返し 扱いを SDK に任せる
func resolveCredentialSource(cfg awsconfig.Config, name string) credentialSource {
	visited := map[string]bool{}
	for {
		profile, ok := cfg.Profile(name)
		if !ok {
			return credentialSource{Name: name}
		}
		if profile.SourceProfile == "" || visited[name] {
			return ownCredentialSource(cfg, profile)
		}
		visited[name] = true
		name = profile.SourceProfile
	}
}

// ownCredentialSource は source_profile をたどらず profile 自身の設定だけで決める
func ownCredentialSource(cfg awsconfig.Config, profile awsconfig.Profile) credentialSource {
	source := credentialSource{Profile: profile}
	if session, ok := awsconfig.ResolveSession(profile, cfg.Sessions); ok {
		source.session = &session
	}
	return source
}

// inDaemon は認証情報を AWS Credential Daemon だけが持ち AWS SDK for Go では得られないかを返す(D42)
// SDK は credential_process より SSO と login_session を先に使うので 足して使えるのはどちらも無い profile だけ
// (AWS CLI は預けるときに login_session を消すが daemon を知らない版でログインし直すと また書かれる)
func (s credentialSource) inDaemon() bool {
	if s.session != nil {
		return s.session.Daemon
	}
	return s.CredentialDaemon != "" && (s.LoginSession || !s.CredentialProcess)
}

// awsCLILoginCommand は失効したときに AWS CLI でログインし直すコマンドを返す
// アクセスキーのように ログインで取り直すものでなければ空
func (s credentialSource) awsCLILoginCommand() string {
	switch {
	case s.session != nil:
		return awsSSOLoginCommand(*s.session)
	case s.LoginSession, strings.HasPrefix(s.CredentialDaemon, "login."):
		return "aws login --profile " + s.Name
	default:
		return ""
	}
}

// awsSSOLoginCommand は AWS CLI で SSO のセッションへログインするコマンドを返す
func awsSSOLoginCommand(session awsconfig.SSOSession) string {
	if session.Profile == "" {
		return "aws sso login --sso-session " + session.Name
	}
	return "aws sso login --profile " + session.Profile
}

// unsupportedLoginError は SSO を使わない profile へのログインを断り 代わりに打つコマンドを案内する
func (s credentialSource) unsupportedLoginError(profile string) error {
	if command := s.awsCLILoginCommand(); command != "" {
		return fmt.Errorf("profile %q は SSO を使っていません: AWS CLI で '%s' を実行してください", profile, command)
	}
	return fmt.Errorf("profile %q は SSO を使っていないため awsp ではログインしません: 認証情報は 'awsp whoami %s' で確認してください", profile, profile)
}
