package releasecmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/git-bug/git-bug/commands/execenv"
)

type showOptions struct {
	outputFormat string
}

func newShowCommand(env *execenv.Env) *cobra.Command {
	opts := showOptions{outputFormat: "default"}

	cmd := &cobra.Command{
		Use:     "show ID-OR-TAG",
		Short:   "Show a release, its body, and asset links",
		Args:    cobra.ExactArgs(1),
		PreRunE: execenv.LoadBackend(env),
		RunE: execenv.CloseBackend(env, func(cmd *cobra.Command, args []string) error {
			return runShow(env, opts, args)
		}),
	}

	flags := cmd.Flags()
	flags.SortFlags = false
	flags.StringVarP(&opts.outputFormat, "format", "f", "default", "default | json")

	return cmd
}

func runShow(env *execenv.Env, opts showOptions, args []string) error {
	prefix := args[0]
	c, err := env.Backend.Releases().ResolvePrefix(prefix)
	if err != nil {
		return err
	}
	snap := c.Snapshot()

	switch opts.outputFormat {
	case "json":
		return env.Out.PrintJSON(map[string]interface{}{
			"id":           snap.Id().String(),
			"repoUrl":      snap.RepoURL,
			"tag":          snap.Tag,
			"name":         snap.Name,
			"body":         snap.Body,
			"url":          snap.URL,
			"target":       snap.TargetCommitish,
			"published":    snap.PublishedAt,
			"created":      snap.CreatedAt,
			"isDraft":      snap.IsDraft,
			"isPrerelease": snap.IsPrerelease,
			"assets":       snap.Assets,
		})
	case "default":
		tag := ""
		if snap.IsDraft {
			tag += " [draft]"
		}
		if snap.IsPrerelease {
			tag += " [pre]"
		}
		env.Out.Printf("# %s — %s%s\n", snap.Tag, snap.Name, tag)
		env.Out.Printf("repo:      %s\n", snap.RepoURL)
		if snap.URL != "" {
			env.Out.Printf("url:       %s\n", snap.URL)
		}
		if !snap.PublishedAt.IsZero() {
			env.Out.Printf("published: %s\n", snap.PublishedAt.UTC().Format("2006-01-02T15:04:05Z"))
		}
		if snap.TargetCommitish != "" {
			env.Out.Printf("target:    %s\n", snap.TargetCommitish)
		}
		if snap.Body != "" {
			env.Out.Println()
			env.Out.Println(snap.Body)
		}
		if len(snap.Assets) > 0 {
			env.Out.Println()
			env.Out.Println("assets:")
			for _, a := range snap.Assets {
				env.Out.Printf("  %s  (%s, %d bytes)\n    %s\n",
					a.Name, a.ContentType, a.Size, a.DownloadURL)
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown format %q", opts.outputFormat)
	}
}
