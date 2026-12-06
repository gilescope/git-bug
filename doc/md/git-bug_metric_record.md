## git-bug metric record

Record a datapoint on a metric series

### Synopsis

Record a datapoint.

The series is identified by NAME plus --label/-l pairs. If no series
with that identity exists yet, it's created implicitly. Per-sample
context (commit sha, host, CI run URL) goes in --attr pairs; these
don't create new series but show up when drilling down.

```
git-bug metric record NAME VALUE [flags]
```

### Examples

```
  # CI run duration for a specific job on a commit
  git-bug metric record ci.job.duration 123.4 \
      --label job=rust-check --label workflow=main --label os=linux \
      --attr commit=abc123 --attr run=https://... \
      --unit s --source github.com/actions

```

### Options

```
  -l, --label strings   Label pair k=v (repeatable). Labels are part of the series identity.
  -a, --attr strings    Per-sample attribute k=v (repeatable). Attrs are NOT part of the series identity.
  -u, --unit string     Unit hint: s, ms, count, bytes, percent, ratio, ...
  -s, --source string   Source label: user, junit, go-test, github.com/actions, ... (default "user")
      --at string       Event time as RFC3339, or a unix-seconds integer. Default: now.
  -h, --help            help for record
```

### SEE ALSO

* [git-bug metric](git-bug_metric.md)	 - List metric series

