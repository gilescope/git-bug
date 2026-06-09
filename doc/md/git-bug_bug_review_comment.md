## git-bug bug review comment

Add a line-anchored comment to an existing review

### Synopsis

Attach a line-anchored comment to an existing review thread on a
pull-request. REVIEW_ID is the review's combined id (or a unique prefix).

For new threads, supply --path and --line (optionally --end-line). For
replies to an existing review comment, supply --reply-to <COMMENT_ID>; --path,
--line and --commit will default to those of the comment being replied to.

--commit defaults to the PR's current head commit.

```
git-bug bug review comment REVIEW_ID [flags]
```

### Options

```
      --path string       File path the comment anchors to
      --line int          Start line (1-based) in the file
      --end-line int      End line (inclusive). Defaults to --line for a single-line anchor.
      --reply-to string   Combined id of a review comment to reply to
      --commit string     Commit hash the comment is anchored to (defaults to PR head)
  -m, --message string    Comment body
  -F, --file string       Take the body from the given file (- for stdin)
      --non-interactive   Do not ask for user input
  -h, --help              help for comment
```

### SEE ALSO

* [git-bug bug review](git-bug_bug_review.md)	 - List reviews on a pull-request

