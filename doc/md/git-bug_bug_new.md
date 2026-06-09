## git-bug bug new

Create a new bug

```
git-bug bug new [flags]
```

### Options

```
  -t, --title string         Provide a title to describe the issue
  -m, --message string       Provide a message to describe the issue
  -F, --file string          Take the message from the given file. Use - to read the message from the standard input
      --non-interactive      Do not ask for user input
      --pr git bug push      Create a pull-request instead of a plain issue. Requires --base and --head. If you later git bug push to a GitHub bridge, the --head branch must already exist on the remote; git-bug does not push branches.
      --base string          For --pr: the base branch the PR targets (e.g. refs/heads/main).
      --head string          For --pr: the head branch the PR proposes to merge.
      --head-commit string   For --pr: the head commit hash. Defaults to the current HEAD of --head if resolvable.
      --draft                For --pr: mark the PR as draft (not ready for review).
  -h, --help                 help for new
```

### SEE ALSO

* [git-bug bug](git-bug_bug.md)	 - List bugs

