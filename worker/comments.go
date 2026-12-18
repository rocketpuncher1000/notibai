package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// maxCommentLookups caps how many new comments one sync reads.
const maxCommentLookups = 30

// commentAPI matches the address of one issue comment or pull request review comment on the API.
func commentAPI(url string) bool {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(api) + `/repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(issues|pulls)/comments/\d+$`).MatchString(url)
}

// addComments finds the notifications where somebody else replied. A notification only says that
// something happened on a thread you opened or joined, which can be a merge or a label, so the newest
// comment is read to see who wrote it. Each comment is read once and the answer is kept. The result is
// a label and an alert, so a failure only means the reply is shown quietly as before.
func (c *Client) addComments(ctx context.Context) {
	if c.comments == nil {
		c.comments = map[string]string{}
	}
	reads := 0
	for i := range c.notes {
		n := &c.notes[i]
		if n.CommentAPI == "" || n.Source == "mentioned" || !commentAPI(n.CommentAPI) {
			continue
		}
		who, known := c.comments[n.CommentAPI]
		if !known && reads < maxCommentLookups {
			reads++
			var ok bool
			if who, ok = c.readCommenter(ctx, n.CommentAPI); ok {
				c.comments[n.CommentAPI] = who
				known = true
			}
		}
		if known && who != "" && !strings.EqualFold(who, c.Login) {
			n.Source, n.Commenter = "comment", who
		}
	}
}

// readCommenter returns who wrote a comment. ok is false when the answer may change next time.
func (c *Client) readCommenter(ctx context.Context, url string) (login string, ok bool) {
	res, err := c.do(ctx, "GET", url, nil, nil)
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone, http.StatusForbidden:
		return "", true // deleted, or not readable with this token
	default:
		return "", false
	}
	var out struct{ User *struct{ Login, Type string } }
	if json.NewDecoder(res.Body).Decode(&out) != nil {
		return "", false
	}
	// Bots such as preview deploys and coverage reports comment on every push, so they are not replies.
	if out.User != nil && out.User.Type != "Bot" && !strings.HasSuffix(out.User.Login, "[bot]") {
		login = out.User.Login
	}
	return login, true
}
