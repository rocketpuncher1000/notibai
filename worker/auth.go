package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// defaultClientID is NotiBai's OAuth app, so people sign in without setting anything up.
// A client ID is public; the device flow uses no client secret, and none belongs here.
// A build can override it with
// -ldflags "-X main.defaultClientID=...".
var defaultClientID = "Ov23liUDNu470eP3lmrJ"

var webBase = "https://github.com"

const scopes = "repo notifications"

type deviceCode struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	URL        string `json:"verification_uri"`
	ExpiresIn  int    `json:"expires_in"`
	Interval   int    `json:"interval"`
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Error   string `json:"error"`
}

func postForm(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", webBase+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "notibai")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return reachError(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub sign-in failed (%s). Check the client ID.", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func startDevice(ctx context.Context, clientID string) (deviceCode, error) {
	var d deviceCode
	err := postForm(ctx, "/login/device/code", url.Values{"client_id": {clientID}, "scope": {scopes}}, &d)
	if err == nil && (d.DeviceCode == "" || d.UserCode == "") {
		err = errors.New("GitHub did not return a code. Check the client ID and that Device Flow is enabled.")
	}
	return d, err
}

// waitDevice polls until the person approves, refuses or the code expires.
func waitDevice(ctx context.Context, clientID string, d deviceCode, unit time.Duration) (tokens, error) {
	wait := time.Duration(max(d.Interval, 5)) * unit
	for {
		select {
		case <-ctx.Done():
			return tokens{}, errors.New("The sign-in code expired. Try again.")
		case <-time.After(wait):
		}
		var t tokens
		err := postForm(ctx, "/login/oauth/access_token", url.Values{
			"client_id":   {clientID},
			"device_code": {d.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}, &t)
		switch {
		case err != nil:
			continue // a network blip; the code is still good
		case t.Access != "":
			return t, nil
		case t.Error == "authorization_pending":
		case t.Error == "slow_down":
			wait += 5 * unit
		case t.Error == "access_denied":
			return tokens{}, errors.New("Sign-in was cancelled on GitHub.")
		default:
			return tokens{}, fmt.Errorf("Sign-in failed: %s", t.Error)
		}
	}
}

func refreshTokens(ctx context.Context, clientID, refresh string) (tokens, error) {
	var t tokens
	err := postForm(ctx, "/login/oauth/access_token", url.Values{
		"client_id":     {clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
	}, &t)
	if err == nil && t.Access == "" {
		err = errors.New("Your sign-in expired. Sign out and sign in again.")
	}
	return t, err
}

func ghAvailable() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// ghToken borrows the GitHub CLI's sign-in. The token is not stored by NotiBai.
func ghToken() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	t := strings.TrimSpace(string(out))
	if err != nil || t == "" {
		return "", errors.New("GitHub CLI is not signed in. Run gh auth login in a terminal, then try again.")
	}
	return t, nil
}
