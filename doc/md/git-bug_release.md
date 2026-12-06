## git-bug release

List releases mirrored from upstream

### Synopsis

List locally-mirrored releases. Use `git-bug bridge pull` first to populate the store from GitHub.

```
git-bug release [flags]
```

### Options

```
  -m, --match string          Substring match against tag, name, or repo URL
      --repo string           Filter to a single repo URL (or unique suffix, e.g. owner/name)
      --include-drafts        Include draft releases (default true)
      --include-prereleases   Include prereleases (default true)
  -f, --format string         Output format: default, json, id (default "default")
  -h, --help                  help for release
```

### SEE ALSO

* [git-bug](git-bug.md)	 - A bug tracker embedded in Git
* [git-bug release show](git-bug_release_show.md)	 - Show a release, its body, and asset links

