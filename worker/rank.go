package main

import (
	"sort"
	"strings"
	"time"
)

const (
	rankReview = iota + 1
	rankBranch
	rankMine // mentions and assignments
	rankLocal
	rankRest
)

// Item is a ranked task as the UI shows it.
type Item struct {
	ID        string       `json:"id"`
	URL       string       `json:"url"`
	Title     string       `json:"title"`
	Repo      string       `json:"repo"`
	Reason    string       `json:"reason"`
	Why       string       `json:"why"`
	Kind      string       `json:"kind"` // review, branch, mention, assigned, mine, local or rest; picks the icon
	Rank      int          `json:"rank"`
	Local     bool         `json:"local"`
	Failing   bool         `json:"failing"`
	Pinned    bool         `json:"pinned"`
	Author    string       `json:"author"`    // who opened it, when GitHub said
	Number    int          `json:"number"`    // the pull request or issue number; 0 for a repository page
	Type      string       `json:"type"`      // "pr", "issue" or ""
	Commenter string       `json:"commenter"` // who wrote a comment you have not read, if anybody
	Updated   time.Time    `json:"updated"`
	Path      string       `json:"path"`    // local clone, if any
	Overlap   []string     `json:"overlap"` // files this pull request changes that you also changed locally
	Clone     *CloneStatus `json:"clone"`
	Todos     []Todo       `json:"todos"` // notes you left on this branch; informational, never changes the rank

	branch   string
	headRepo string
	comment  string // API address of the newest comment from somebody else, if there is one
}

// Rank merges tasks that share a URL, keeping the most important reason.
func Rank(tasks []Task, repos []Repo) []Item {
	cloned := map[string]bool{}
	branches := map[string]bool{} // "owner/repo branch"
	for _, r := range repos {
		for _, s := range r.Slugs {
			cloned[s] = true
			if r.Branch != "" && r.Branch != "HEAD" && r.Branch != "main" && r.Branch != "master" {
				branches[s+" "+r.Branch] = true
			}
		}
	}

	paths := map[string]string{}     // slug, or "slug branch", to a folder
	changed := map[string][]string{} // folder to the files changed there and not pushed yet
	todos := map[string][]Todo{}     // folder to the notes on its checked-out branch
	for _, r := range repos {
		changed[r.Path], todos[r.Path] = r.Changed, r.Todos
		for _, s := range r.Slugs {
			if _, ok := paths[s]; !ok {
				paths[s] = r.Path
			}
			paths[s+" "+r.Branch] = r.Path
		}
	}

	byURL := map[string]Item{}
	for _, t := range tasks {
		repo, head := strings.ToLower(t.Repo), strings.ToLower(t.HeadRepo)
		// Another person's fork can use the same branch name, such as develop, without being your branch.
		fork := head != "" && head != repo
		onBranch := t.Branch != "" && (branches[head+" "+t.Branch] ||
			(branches[repo+" "+t.Branch] && (!fork || t.Source == "authored")))
		it := Item{
			ID: t.URL, URL: t.URL, Title: t.Title, Repo: t.Repo, Updated: t.Updated,
			Local:   cloned[repo] || cloned[head],
			Failing: t.Checks == "FAILURE" || t.Checks == "ERROR",
			Author:  t.Author,
			branch:  t.Branch, headRepo: t.HeadRepo,
		}
		if t.Source == "comment" {
			it.comment, it.Commenter = t.CommentAPI, t.Commenter
		}
		it.Type, it.Number = refOf(t.URL)
		for _, key := range []string{repo + " " + t.Branch, repo, head} {
			if it.Path = paths[key]; it.Path != "" {
				break
			}
		}
		if !onBranch && it.Path != "" {
			it.Overlap = overlap(t.Files, changed[it.Path])
		}
		switch {
		case t.Source == "review":
			it.Rank, it.Kind, it.Reason, it.Why = rankReview, "review", "Review requested", "You were asked to review this."
		case onBranch:
			it.Rank, it.Kind, it.Reason, it.Why = rankBranch, "branch", "Your branch", "This pull request matches your checked-out branch, "+t.Branch+"."
		case t.Source == "mentioned":
			it.Rank, it.Kind, it.Reason, it.Why = rankMine, "mention", "Mentioned you", "Mentions are shown even without a local clone."
		case t.Source == "assigned":
			it.Rank, it.Kind, it.Reason, it.Why = rankMine, "assigned", "Assigned to you", "You are assigned to this."
		case t.Source == "comment":
			it.Rank, it.Kind, it.Reason = rankMine, "comment", "New comment"
			it.Why = t.Commenter + " commented on this."
		case t.Source == "new" && it.Local:
			// Quiet on purpose: Local only, never Focus, never an alert.
			it.Rank, it.Kind, it.Reason = rankLocal, "local", "New pull request"
			it.Why = "Opened by " + t.Author + " in a repository cloned on this machine. Nobody has asked you to review it."
			if t.Author == "" {
				it.Why = "Opened recently in a repository cloned on this machine. Nobody has asked you to review it."
			}
		case t.Source == "new":
			continue
		default:
			it.Rank, it.Kind, it.Reason, it.Why = rankRest, "rest", "Subscribed", "You follow this. It is not cloned here."
			if t.Source == "authored" {
				it.Kind, it.Reason, it.Why = "mine", "Your pull request", "You opened this. It is not cloned here."
			}
			if it.Local {
				it.Rank, it.Why = rankLocal, "Activity in a repository cloned on this machine."
				if it.Kind == "rest" {
					it.Kind = "local"
				}
			}
		}

		if it.Kind == "branch" {
			it.Todos = todos[it.Path]
		}

		old, ok := byURL[it.ID]
		if !ok {
			byURL[it.ID] = it
			continue
		}
		best := old
		if it.Rank < old.Rank {
			best = it
		}
		best.Local = old.Local || it.Local
		best.Failing = old.Failing || it.Failing
		if best.Author == "" {
			best.Author = old.Author + it.Author
		}
		if best.comment == "" {
			best.comment, best.Commenter = old.comment+it.comment, old.Commenter+it.Commenter
		}
		for _, other := range []Item{old, it} {
			if best.branch == "" {
				best.branch, best.headRepo = other.branch, other.headRepo
			}
			if best.Path == "" {
				best.Path = other.Path
			}
			if len(best.Overlap) == 0 {
				best.Overlap = other.Overlap
			}
			if len(best.Todos) == 0 {
				best.Todos = other.Todos
			}
		}
		if it.Updated.After(old.Updated) {
			best.Updated = it.Updated
		} else {
			best.Updated = old.Updated
		}
		byURL[it.ID] = best
	}

	status := map[string]*CloneStatus{}
	for _, r := range repos {
		status[r.Path] = r.Status
	}
	items := make([]Item, 0, len(byURL))
	for _, it := range byURL {
		it.Clone = status[it.Path]
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch {
		case a.Rank != b.Rank:
			return a.Rank < b.Rank
		case a.Local != b.Local:
			return a.Local
		case !a.Updated.Equal(b.Updated):
			return a.Updated.After(b.Updated)
		}
		return a.ID < b.ID
	})
	return items
}

// overlap returns the pull request files that were also changed locally, in the pull request's order.
func overlap(pr, local []string) []string {
	if len(pr) == 0 || len(local) == 0 {
		return nil
	}
	mine := make(map[string]bool, len(local))
	for _, f := range local {
		mine[f] = true
	}
	var out []string
	for _, f := range pr {
		if mine[f] {
			out = append(out, f)
		}
	}
	return out
}

// isMuted is true for items from a repository the person muted.
func isMuted(it Item, cfg Config) bool { return cfg.Muted[strings.ToLower(it.Repo)] }

// isHidden is true for items marked done or still snoozed, which Restore brings back.
func isHidden(it Item, cfg Config, now time.Time) bool {
	if at, ok := cfg.Done[it.ID]; ok && !it.Updated.After(at) {
		return true
	}
	until, ok := cfg.Snoozed[it.ID]
	return ok && now.Before(until)
}

// Visible drops muted, done and snoozed items and puts pinned ones first.
func Visible(items []Item, cfg Config, now time.Time) []Item {
	out := []Item{}
	for _, it := range items {
		if isMuted(it, cfg) || isHidden(it, cfg, now) {
			continue
		}
		it.Pinned = cfg.Pinned[it.ID]
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pinned && !out[j].Pinned })
	return out
}

// CountHidden counts the items that Restore would bring back. Muted items are not counted.
func CountHidden(items []Item, cfg Config, now time.Time) int {
	n := 0
	for _, it := range items {
		if !isMuted(it, cfg) && isHidden(it, cfg, now) {
			n++
		}
	}
	return n
}
