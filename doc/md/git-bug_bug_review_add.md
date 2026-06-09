## git-bug bug review add

Record a review on a pull-request

### Synopsis

Record a review verdict (approve, request-changes, or comment) on a
pull-request. Exactly one of --approve / --request-changes / --comment must
be supplied. By default the review is anchored to the PR's current head
commit; override with --commit.

```
git-bug bug review add [BUG_ID] [flags]
```

### Options

```
      --approve           Approve the pull-request
      --request-changes   Request changes on the pull-request
      --comment           Leave a comment-only review (no verdict)
  -m, --message string    Review body
  -F, --file string       Take the review body from the given file (- for stdin)
      --commit string     Commit hash the review is anchored to (defaults to the PR's head commit)
      --non-interactive   Do not ask for user input
  -h, --help              help for add
```

### SEE ALSO

* [git-bug bug review](git-bug_bug_review.md)	 - List reviews on a pull-request

