package mcp

import (
	"context"
	"errors"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kagamirror123/awsp/internal/awsp"
)

// WhoamiInput は whoami ツールの入力
type WhoamiInput struct {
	// Profile は caller identity を確認する対象の AWS profile 名(list_profiles で得られる名前)
	Profile string `json:"profile" jsonschema:"AWS profile name from list_profiles to check the caller identity for"`
}

// whoami は whoami ツールのハンドラ
// STS を叩いて caller identity を取得する 自動ログインは行わない(失敗時は login を案内する)
func (h *handlers) whoami(ctx context.Context, _ *sdkmcp.CallToolRequest, in WhoamiInput) (*sdkmcp.CallToolResult, awsp.IdentityReport, error) {
	if in.Profile == "" {
		return nil, awsp.IdentityReport{}, errors.New("profile は必須です: list_profiles で名前を確認してください")
	}

	// daemon が持つセッションの profile は SDK で確かめず AWS CLI を案内する(D42)
	cfg, err := h.deps.Profiles.Load(ctx)
	if err != nil {
		return nil, awsp.IdentityReport{}, err
	}
	if err := awsp.DaemonIdentityError(cfg, in.Profile); err != nil {
		return nil, awsp.IdentityReport{}, err
	}

	identity, err := awsp.Whoami(ctx, h.deps.AWS, in.Profile)
	if err != nil {
		return nil, awsp.IdentityReport{}, err
	}

	return nil, awsp.IdentityReport{SchemaVersion: 1, Identity: identity}, nil
}
