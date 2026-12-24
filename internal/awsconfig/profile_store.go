// Package awsconfig は AWS shared config から profile と sso-session を読み取る
package awsconfig

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
)

const (
	profileSection    = "profile"
	ssoSessionSection = "sso-session"

	// defaultProfile は profile を指定しないときに SDK と AWS CLI が使う名前
	// 見出しは [default] か [profile default]
	defaultProfile = "default"

	// defaultSSORegistrationScope は sso_registration_scopes 未設定時の既定値
	defaultSSORegistrationScope = "sso:account:access"

	// credentialStorageDaemon は credential_storage で AWS Credential Daemon に預けることを表す値
	credentialStorageDaemon = "daemon"
)

// Profile は ~/.aws/config から抽出した profile 情報
// list とインタラクティブ UI の表示に使う
type Profile struct {
	Name          string `json:"name"`
	Region        string `json:"region,omitempty"`
	Output        string `json:"output,omitempty"`
	SSOSession    string `json:"ssoSession,omitempty"`
	SSOStartURL   string `json:"ssoStartUrl,omitempty"`
	SSORegion     string `json:"ssoRegion,omitempty"`
	SSOAccountID  string `json:"ssoAccountId,omitempty"`
	SSORoleName   string `json:"ssoRoleName,omitempty"`
	RoleARN       string `json:"roleArn,omitempty"`
	SourceProfile string `json:"sourceProfile,omitempty"`
	// CredentialDaemon は AWS Credential Daemon に預けた認証情報の名前(credential_daemon)
	// AWS CLI が書くもので sso. login. keys. で始まる 預けていなければ空
	CredentialDaemon string `json:"-"`
	// LoginSession と CredentialProcess は login_session(aws login)と credential_process の有無
	// 認証情報をどこから得る profile かの判定だけに使うので値は持たない
	LoginSession      bool `json:"-"`
	CredentialProcess bool `json:"-"`
}

// IsSSO は SSO 関連設定があるかを返す
func (p Profile) IsSSO() bool {
	return p.SSOSession != "" || p.SSOStartURL != "" || p.SSOAccountID != "" || p.SSORoleName != ""
}

// SSOSession は `[sso-session NAME]` セクションから抽出した情報
// legacy 形式(profile に sso_start_url を直書きし sso-session を使わない形式)は
// ResolveSession が Name を空にした合成セッションとして返す
type SSOSession struct {
	// Name は sso-session の名前 legacy 形式では空文字
	Name string
	// StartURL は sso_start_url
	StartURL string
	// Region は sso_region
	Region string
	// RegistrationScopes は sso_registration_scopes をカンマ区切りで分解したもの
	// 未設定時は defaultSSORegistrationScope を 1 件持つ
	RegistrationScopes []string
	// Profile はこのセッションを使う profile の 1 つ どの profile も使っていなければ空
	Profile string
	// Daemon は SSO のトークンを AWS Credential Daemon が持つか
	// [sso-session] の credential_storage = daemon か このセッションを使う profile の credential_daemon で決まる
	// true のとき トークンは ~/.aws/sso/cache に無く awsp はキャッシュを読まず ログインもしない
	Daemon bool
}

// CacheKey は ~/.aws/sso/cache のトークンファイル名算出に使うキーを返す
// sso-session 形式ならセッション名 legacy 形式なら start URL を返す
func (s SSOSession) CacheKey() string {
	return cmp.Or(s.Name, s.StartURL)
}

// DisplayName は人に見せる名前を返す legacy 形式では start URL を使う
func (s SSOSession) DisplayName() string {
	return cmp.Or(s.CacheKey(), "(unnamed)")
}

// DualStack はアクセスポータルの URL が dual-stack(*.app.aws)かどうかを返す
// dual-stack に移した Identity Center は IdP に dual-stack の ACS URL しか無いことがあり
// IPv4 の OIDC エンドポイントから認可を始めると IdP に弾かれる(D37)
func (s SSOSession) DualStack() bool {
	u, err := url.Parse(s.StartURL)
	return err == nil && strings.HasSuffix(u.Hostname(), ".app.aws")
}

// IsLegacy は sso-session を使わない旧形式(profile 直書き)かどうかを返す
func (s SSOSession) IsLegacy() bool {
	return s.Name == ""
}

// Section はこのセッションの設定を AWS config のどこに書くかを返す
func (s SSOSession) Section() string {
	if s.IsLegacy() {
		// default は見出しが 2 通りあるので 見出しではなく名前で示す
		return "profile " + s.Profile
	}
	return "[sso-session " + s.Name + "]"
}

// ResolveSession は profile が属する sso-session を解決する
// 戻り値の bool が false の場合 profile は SSO を使っていない(静的認証情報や role のみ等)
func ResolveSession(profile Profile, sessions []SSOSession) (SSOSession, bool) {
	if profile.SSOSession != "" {
		for _, session := range sessions {
			if session.Name == profile.SSOSession {
				session.Profile = profile.Name
				return session, true
			}
		}
		// [sso-session] ブロックが見つからなくてもセッション名自体は
		// キャッシュキーとして機能するため合成して返す
		return SSOSession{
			Name:               profile.SSOSession,
			RegistrationScopes: []string{defaultSSORegistrationScope},
			Profile:            profile.Name,
			Daemon:             profile.CredentialDaemon != "",
		}, true
	}

	if profile.SSOStartURL != "" {
		// legacy 形式は預け先を profile ごとに持つ(AWS CLI は同じ start URL の profile すべてに書く)
		return SSOSession{
			StartURL:           profile.SSOStartURL,
			Region:             profile.SSORegion,
			RegistrationScopes: []string{defaultSSORegistrationScope},
			Profile:            profile.Name,
			Daemon:             profile.CredentialDaemon != "",
		}, true
	}

	return SSOSession{}, false
}

// ProfileStore は ~/.aws/config からプロファイルと sso-session を読み取る
type ProfileStore struct {
	configPath string
}

// NewProfileStore は config ファイルのパスを受け取る
func NewProfileStore(configPath string) *ProfileStore {
	return &ProfileStore{configPath: configPath}
}

// ConfigPath は読み取り対象の config ファイルパスを返す
func (s *ProfileStore) ConfigPath() string {
	return s.configPath
}

// Config は config を 1 回読んで得た profile と sso-session
// どちらも名前の昇順に並ぶ
type Config struct {
	// Path は読み取り元のファイル
	Path     string
	Profiles []Profile
	Sessions []SSOSession
	// Default は [default] の設定 無いときと [profile default] もあるときは nil
	// 一覧・選択画面・補完には出さないので Profiles と分ける 名前か source_profile で指されたときに使う
	Default *Profile
}

// Profile は名前で profile を探す
func (c Config) Profile(name string) (Profile, bool) {
	if i := slices.IndexFunc(c.Profiles, func(p Profile) bool { return p.Name == name }); i >= 0 {
		return c.Profiles[i], true
	}
	if name == defaultProfile && c.Default != nil {
		return *c.Default, true
	}
	return Profile{}, false
}

// Load は config を 1 回だけ読み profile と sso-session をまとめて返す
func (s *ProfileStore) Load(ctx context.Context) (Config, error) {
	select {
	case <-ctx.Done():
		return Config{}, ctx.Err()
	default:
	}

	file, err := os.Open(s.configPath)
	if err != nil {
		return Config{}, fmt.Errorf("AWS config を開けません: %s: %w", s.configPath, err)
	}
	defer func() {
		_ = file.Close()
	}()

	profileSet := make(map[string]*Profile)
	sessionSet := make(map[string]*SSOSession)
	var defaultSection *Profile

	var currentProfile *Profile
	var currentSession *SSOSession
	// nested は直前のキーの値が空で 続く字下げの行がそのサブ設定(s3 = の下など)になる状態
	nested := false

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if isBlankOrComment(line) {
			continue
		}

		if sectionType, sectionName, ok := parseSectionHeader(line); ok {
			currentProfile, currentSession, nested = nil, nil, false
			switch {
			case sectionType == defaultProfile && sectionName == "":
				defaultSection = cmp.Or(defaultSection, &Profile{Name: defaultProfile})
				currentProfile = defaultSection
			case sectionName == "":
				// [profile] のように名前の無いセクションは SDK も使わない
			case sectionType == profileSection:
				if _, exists := profileSet[sectionName]; !exists {
					profileSet[sectionName] = &Profile{Name: sectionName}
				}
				currentProfile = profileSet[sectionName]
			case sectionType == ssoSessionSection:
				if _, exists := sessionSet[sectionName]; !exists {
					sessionSet[sectionName] = &SSOSession{Name: sectionName}
				}
				currentSession = sessionSet[sectionName]
			}
			continue
		}

		key, value, ok := parseKeyValue(line)
		if !ok || nested && isIndented(line) {
			continue
		}
		nested = value == "" && key != ""
		if currentProfile != nil {
			applyProfileField(currentProfile, key, value)
		}
		if currentSession != nil {
			applySessionField(currentSession, key, value)
		}
	}

	if err := scanner.Err(); err != nil {
		return Config{}, fmt.Errorf("AWS config の読み取りに失敗: %s: %w", s.configPath, err)
	}

	profiles := make([]Profile, 0, len(profileSet))
	for _, profile := range profileSet {
		profiles = append(profiles, *profile)
	}
	sort.Slice(profiles, func(i int, j int) bool {
		return profiles[i].Name < profiles[j].Name
	})

	if profileSet[defaultProfile] != nil {
		// [profile default] があれば SDK は [default] を混ぜずに捨てる
		defaultSection = nil
	}
	sessionUsers := slices.Clone(profiles)
	if defaultSection != nil {
		sessionUsers = append(sessionUsers, *defaultSection)
	}
	for _, profile := range sessionUsers {
		session := sessionSet[profile.SSOSession]
		if session == nil {
			continue
		}
		session.Profile = cmp.Or(session.Profile, profile.Name)
		// 保存先を file に戻しても次のサインインまで credential_daemon が残る。
		session.Daemon = session.Daemon || profile.CredentialDaemon != ""
	}

	sessions := make([]SSOSession, 0, len(sessionSet))
	for _, session := range sessionSet {
		if len(session.RegistrationScopes) == 0 {
			session.RegistrationScopes = []string{defaultSSORegistrationScope}
		}
		sessions = append(sessions, *session)
	}
	sort.Slice(sessions, func(i int, j int) bool {
		return sessions[i].Name < sessions[j].Name
	})

	return Config{Path: s.configPath, Profiles: profiles, Sessions: sessions, Default: defaultSection}, nil
}

// ここから下の行の読み方は AWS SDK for Go(config/internal/ini)に合わせる
// 表示・ログイン先と SDK が実際に使う認証情報がずれると 別のアカウントを開いてしまうため
// SDK は = の無い字下げの行を前の値の続きとしてつなぐが つないだ値は使えないので そこは写していない

func isBlankOrComment(line string) bool {
	line = strings.TrimLeft(line, " \t")
	return strings.TrimSpace(line) == "" || line[0] == '#' || line[0] == ';'
}

func isIndented(line string) bool {
	return line[0] == ' ' || line[0] == '\t'
}

// parseSectionHeader は "[種類 名前]" を分ける 行末のコメントは落とす
// [default] のように 1 語だけなら名前を空にして返す
func parseSectionHeader(line string) (sectionType string, name string, ok bool) {
	header, _, _ := strings.Cut(line, "#")
	header, _, _ = strings.Cut(header, ";")
	header = strings.TrimSpace(header)
	if len(header) < 2 || header[0] != '[' || header[len(header)-1] != ']' {
		return "", "", false
	}

	section := strings.TrimSpace(header[1 : len(header)-1])
	if i := strings.IndexAny(section, " \t"); i >= 0 {
		return section[:i], strings.TrimLeft(section[i:], " \t"), true
	}
	return section, "", true
}

// parseKeyValue は "キー = 値" を分ける 区切りは = と : の先に出るほう
// SDK は 字下げした行だけ 値を取り出してからコメントを落とす
func parseKeyValue(line string) (key string, value string, ok bool) {
	indented := isIndented(line)
	if !indented {
		line = trimComment(line)
	}
	i := strings.IndexAny(line, "=:")
	if i < 0 {
		return "", "", false
	}
	key, value = strings.ToLower(strings.TrimSpace(line[:i])), unquote(strings.TrimSpace(line[i+1:]))
	if indented {
		value = strings.TrimSpace(trimComment(value))
	}
	return key, value, true
}

// trimComment は空白の後ろにある # か ; から後ろを落とす(アクセスポータルの URL は # を含む)
func trimComment(s string) string {
	for _, mark := range []string{" #", " ;", "\t#", "\t;"} {
		s, _, _ = strings.Cut(s, mark)
	}
	return s
}

// unquote は値の両端が同じ引用符のときだけ外す
func unquote(value string) string {
	if n := len(value); n >= 2 && value[0] == value[n-1] && (value[0] == '"' || value[0] == '\'') {
		return value[1 : n-1]
	}
	return value
}

func applyProfileField(profile *Profile, key string, value string) {
	switch key {
	case "region":
		profile.Region = value
	case "output":
		profile.Output = value
	case "sso_session":
		profile.SSOSession = value
	case "sso_start_url":
		profile.SSOStartURL = value
	case "sso_region":
		profile.SSORegion = value
	case "sso_account_id":
		profile.SSOAccountID = value
	case "sso_role_name":
		profile.SSORoleName = value
	case "role_arn":
		profile.RoleARN = value
	case "source_profile":
		profile.SourceProfile = value
	case "credential_daemon":
		profile.CredentialDaemon = value
	case "login_session":
		profile.LoginSession = value != ""
	case "credential_process":
		profile.CredentialProcess = value != ""
	}
}

func applySessionField(session *SSOSession, key string, value string) {
	switch key {
	case "sso_start_url":
		session.StartURL = value
	case "sso_region":
		session.Region = value
	case "credential_storage":
		session.Daemon = strings.EqualFold(value, credentialStorageDaemon)
	case "sso_registration_scopes":
		session.RegistrationScopes = splitScopes(value)
	}
}

func splitScopes(value string) []string {
	parts := strings.Split(value, ",")
	scopes := make([]string, 0, len(parts))
	for _, part := range parts {
		scope := strings.TrimSpace(part)
		if scope != "" {
			scopes = append(scopes, scope)
		}
	}
	return scopes
}
