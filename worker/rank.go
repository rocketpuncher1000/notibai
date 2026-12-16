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
	ID      string    `json:"id"`
	URL     string    `json:"url"`
	Title   string    `json:"title"`
	Repo    string    `json:"repo"`
	Reason  string    `json:"reason"`
	Why     string    `json:"why"`
	Rank    int       `json:"rank"`
	Local   bool      `json:"local"`
	Failing bool      `json:"failing"`
	Pinned  bool      `json:"pinned"`
	Updated time.Time `json:"updated"`
	Path    string    `json:"path"` // local clone, if any

	branch   string
	headRepo string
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

	paths := map[string]string{} // slug, or "slug branch", to a folder
	for _, r := range repos {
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
		onBranch := t.Branch != "" && (branches[repo+" "+t.Branch] || branches[head+" "+t.Branch])
		it := Item{
			ID: t.URL, URL: t.URL, Title: t.Title, Repo: t.Repo, Updated: t.Updated,
			Local:   cloned[repo] || cloned[head],
			Failing: t.Checks == "FAILURE" || t.Checks == "ERROR",
			branch:  t.Branch, headRepo: t.HeadRepo,
		}
		for _, key := range []string{repo + " " + t.Branch, repo, head} {
			if it.Path = paths[key]; it.Path != "" {
				break
			}
		}
		switch {
		case t.Source == "review":
			it.Rank, it.Reason, it.Why = rankReview, "Review requested", "You were asked to review this."
		case onBranch:
			it.Rank, it.Reason, it.Why = rankBranch, "Your branch", "This pull request matches your checked-out branch, "+t.Branch+"."
		case t.Source == "mentioned":
			it.Rank, it.Reason, it.Why = rankMine, "Mentioned you", "Mentions are shown even without a local clone."
		case t.Source == "assigned":
			it.Rank, it.Reason, it.Why = rankMine, "Assigned to you", "You are assigned to this."
		default:
			it.Rank, it.Reason, it.Why = rankRest, "Subscribed", "You follow this. It is not cloned here."
			if t.Source == "authored" {
				it.Reason, it.Why = "Your pull request", "You opened this. It is not cloned here."
			}
			if it.Local {
				it.Rank, it.Why = rankLocal, "Activity in a repository cloned on this machine."
			}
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
		for _, other := range []Item{old, it} {
			if best.branch == "" {
				best.branch, best.headRepo = other.branch, other.headRepo
			}
			if best.Path == "" {
				best.Path = other.Path
			}
		}
		if it.Updated.After(old.Updated) {
			best.Updated = it.Updated
		} else {
			best.Updated = old.Updated
		}
		byURL[it.ID] = best
	}

	items := make([]Item, 0, len(byURL))
	for _, it := range byURL {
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

// Visible drops done and snoozed items and puts pinned ones first.
func Visible(items []Item, cfg Config, now time.Time) []Item {
	out := []Item{}
	for _, it := range items {
		if at, ok := cfg.Done[it.ID]; ok && !it.Updated.After(at) {
			continue
		}
		if until, ok := cfg.Snoozed[it.ID]; ok && now.Before(until) {
			continue
		}
		it.Pinned = cfg.Pinned[it.ID]
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pinned && !out[j].Pinned })
	return out
}
