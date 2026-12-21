package cmd

import (
	"context"
	"os"

	"github.com/kagamirror123/awsp/internal/awsconfig"
	"github.com/kagamirror123/awsp/internal/awsp"
	"github.com/kagamirror123/awsp/internal/ssocache"
)

type profileStoreAdapter struct {
	store *awsconfig.ProfileStore
}

// Load は config を 1 回読み profile 一覧に D9 の認証状態(sso-session の状態 / 残り時間 / 認証情報取得)を付与して
// 読み込んだ設定と共に返す
// awsp.BuildProfileList と同じくローカルファイル(ssocache)だけを読み ネットワークは使わない
func (a profileStoreAdapter) Load(ctx context.Context) (awsp.ProfileList, awsconfig.Config, error) {
	cfg, err := a.store.Load(ctx)
	if err != nil {
		return awsp.ProfileList{}, awsconfig.Config{}, err
	}

	ssoCacheDir, err := ssocache.DefaultCacheDir()
	if err != nil {
		return awsp.ProfileList{}, awsconfig.Config{}, err
	}
	cliCacheDir, err := cliCacheDirOrEmpty()
	if err != nil {
		return awsp.ProfileList{}, awsconfig.Config{}, err
	}

	list, err := awsp.BuildProfileList(cfg.Profiles, cfg.Sessions, awsp.ProfileListOptions{
		ConfigFile:     a.store.ConfigPath(),
		CurrentProfile: os.Getenv("AWS_PROFILE"),
		SSOCacheDir:    ssoCacheDir,
		CLICacheDir:    cliCacheDir,
		Grace:          defaultGrace,
	})
	if err != nil {
		return awsp.ProfileList{}, awsconfig.Config{}, err
	}

	return list, cfg, nil
}
