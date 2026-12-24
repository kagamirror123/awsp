package awsp

import (
	"errors"
	"fmt"

	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// ErrCredentialDaemon は認証情報を AWS Credential Daemon が持つため awsp が扱わないことを表す(D42)
var ErrCredentialDaemon = errors.New("認証情報は AWS Credential Daemon が持っています")

// daemonLoginError は daemon が持つ sso-session へのログインを断り AWS CLI でのログインを案内する
// awsp のログインはトークンを ~/.aws/sso/cache に書くので 利用者が daemon に預けた選択を崩してしまう
func daemonLoginError(session awsconfig.SSOSession) error {
	return fmt.Errorf(
		"%w: awsp はトークンをファイルに保存するためログインしません: AWS CLI で '%s' を実行してください",
		ErrCredentialDaemon, awsSSOLoginCommand(session),
	)
}

// DaemonIdentityError は profile の認証情報を daemon だけが持つとき ErrCredentialDaemon を返す それ以外は nil
// AWS SDK for Go は credential_daemon を読めず credential_process より sso_session を先に使うため
// SDK で確かめると ~/.aws/sso/cache に残った古いトークンで答えるか 失効と誤って判断してしまう
func DaemonIdentityError(cfg awsconfig.Config, profile string) error {
	if resolveCredentialSource(cfg, profile).inDaemon() {
		return ErrCredentialDaemon
	}
	return nil
}
