// Package releasecmd is the `git-bug release` command tree: list, show.
// Releases are mirrored from upstream (GitHub) by the bridge — there
// is no `release create` user command in v1; the import flow is the
// only writer.
package releasecmd

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/commands/execenv"
)

const entityGroup = "release"

type listOptions struct {
	match         string
	repo          string
	includeDrafts bool
	includePre    bool
	outputFormat  string
}

func NewReleaseCommand(env *execenv.Env) *cobra.Command {
	opts := listOptions{
		outputFormat:  "default",
		includeDrafts: true,
		includePre:    true,
	}

	cmd := &cobra.Command{
		Use:     "release",
		Short:   "List releases mirrored from upstream",
		Long:    "List locally-mirrored releases. Use `git-bug bridge pull` first to populate the store from GitHub.",
		PreRunE: execenv.LoadBackend(env),
		RunE: execenv.CloseBackend(env, func(cmd *cobra.Command, args []string) error {
			return runList(env, opts)
		}),
	}

	flags := cmd.Flags()
	flags.SortFlags = false
	flags.StringVarP(&opts.match, "match", "m", "",
		"Substring match against tag, name, or repo URL")
	flags.StringVar(&opts.repo, "repo", "",
		"Filter to a single repo URL (or unique suffix, e.g. owner/name)")
	flags.BoolVar(&opts.includeDrafts, "include-drafts", opts.includeDrafts,
		"Include draft releases")
	flags.BoolVar(&opts.includePre, "include-prereleases", opts.includePre,
		"Include prereleases")
	flags.StringVarP(&opts.outputFormat, "format", "f", "default",
		"Output format: default, json, id")

	cmd.AddCommand(newShowCommand(env))

	return cmd
}

func runList(env *execenv.Env, opts listOptions) error {
	ids := env.Backend.Releases().AllIds()
	rows := make([]*cache.ReleaseExcerpt, 0, len(ids))
	for _, id := range ids {
		e, err := env.Backend.Releases().ResolveExcerpt(id)
		if err != nil {
			return err
		}
		if !opts.includeDrafts && e.IsDraft {
			continue
		}
		if !opts.includePre && e.IsPrerelease {
			continue
		}
		if opts.repo != "" && !strings.Contains(e.RepoURL, opts.repo) {
			continue
		}
		if opts.match != "" &&
			!strings.Contains(e.Tag, opts.match) &&
			!strings.Contains(e.Name, opts.match) &&
			!strings.Contains(e.RepoURL, opts.match) {
			continue
		}
		rows = append(rows, e)
	}

	// Newest-published first; releases without a publication date
	// (drafts) fall to the bottom.
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].PublishedUnixTime > rows[j].PublishedUnixTime
	})

	switch opts.outputFormat {
	case "id":
		for _, r := range rows {
			env.Out.Println(r.Id().String())
		}
		return nil
	case "json":
		out := make([]map[string]interface{}, 0, len(rows))
		for _, r := range rows {
			out = append(out, map[string]interface{}{
				"id":           r.Id().String(),
				"repoUrl":      r.RepoURL,
				"tag":          r.Tag,
				"name":         r.Name,
				"url":          r.URL,
				"published":    formatTime(r.PublishedUnixTime),
				"isDraft":      r.IsDraft,
				"isPrerelease": r.IsPrerelease,
				"assetCount":   r.AssetCount,
				"target":       r.TargetCommitish,
			})
		}
		return env.Out.PrintJSON(out)
	case "default":
		for _, r := range rows {
			tag := ""
			if r.IsDraft {
				tag += " [draft]"
			}
			if r.IsPrerelease {
				tag += " [pre]"
			}
			published := formatTime(r.PublishedUnixTime)
			repo := shortRepo(r.RepoURL)
			env.Out.Printf("%s\t%s\t%s\t%s\t%d assets%s\n",
				r.Id().Human(), repo, r.Tag, published, r.AssetCount, tag)
		}
		return nil
	default:
		return fmt.Errorf("unknown format %q", opts.outputFormat)
	}
}

// shortRepo trims the URL down to "owner/name" for compact display,
// or returns the URL unchanged if it doesn't parse that way.
func shortRepo(url string) string {
	if url == "" {
		return "-"
	}
	const githubPrefix = "https://github.com/"
	if strings.HasPrefix(url, githubPrefix) {
		return strings.TrimSuffix(url[len(githubPrefix):], "/")
	}
	return url
}

func formatTime(unixT int64) string {
	if unixT <= 0 {
		return "-"
	}
	return time.Unix(unixT, 0).UTC().Format(time.RFC3339)
}
