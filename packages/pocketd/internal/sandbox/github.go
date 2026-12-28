package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"pocketd/internal/proto"
)

const (
	GitHubAPI = "https://api.github.com"
	// expiryHeader says when the token that asked stops working; a token with no end has none.
	expiryHeader = "github-authentication-token-expiration"
)

// expiryLayouts are the ways GitHub writes it.
var expiryLayouts = []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"}

var errGitHubToken = errors.New("GitHub didn't accept this token")

// SignInGitHub keeps the token once GitHub says whose it is, and sends it to every machine.
func (s *Service) SignInGitHub(ctx context.Context, token string) error {
	who, err := githubUser(ctx, s.GitHub, token)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(who)
	if err != nil {
		return err
	}
	return s.setSignIn("github_token = ?, github_user = ?", token, string(raw))
}

func githubUser(ctx context.Context, api, token string) (proto.SandboxGitHub, error) {
	var who proto.SandboxGitHub
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return who, errGitHubToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/user", nil)
	if err != nil {
		return who, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return who, errors.New("Couldn't reach GitHub")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return who, errGitHubToken
	default:
		return who, errors.New("GitHub couldn't check the token: " + res.Status)
	}
	var user struct {
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&user); err != nil || user.Login == "" {
		return who, errors.New("GitHub didn't say whose token this is")
	}
	who.Login, who.Name, who.Avatar = user.Login, user.Name, user.AvatarURL
	for _, layout := range expiryLayouts {
		if at, err := time.Parse(layout, res.Header.Get(expiryHeader)); err == nil {
			who.Expires = at.UnixMilli()
		}
	}
	return who, nil
}
