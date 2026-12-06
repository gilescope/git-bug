## git-bug metric

List metric series

### Synopsis

List locally known metric series. Each series is a (name, labels) pair with a time-series of values attached.

```
git-bug metric [flags]
```

### Options

```
  -m, --match string    Substring match against the canonical label key name{k=v,...}
  -f, --format string   Output format: default, json, id (default "default")
  -h, --help            help for metric
```

### SEE ALSO

* [git-bug](git-bug.md)	 - A bug tracker embedded in Git
* [git-bug metric record](git-bug_metric_record.md)	 - Record a datapoint on a metric series
* [git-bug metric retire](git-bug_metric_retire.md)	 - Mark a metric series inactive
* [git-bug metric show](git-bug_metric_show.md)	 - Show a metric series and its points

