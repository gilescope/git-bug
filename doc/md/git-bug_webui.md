## git-bug webui

Launch the web UI

### Synopsis

Launch the web UI.

Available git config:
  git-bug.webui.open [bool]: control the automatic opening of the web UI in the default browser

```text
git-bug webui [flags]
```

### Options

```text
      --bind string    Network address to bind to (default to 127.0.0.1) (default "127.0.0.1")
  -p, --port int       Port to listen on (default to random available port)
      --open           Automatically open the web UI in the default browser
      --no-open        Prevent the automatic opening of the web UI in the default browser
      --read-only      Whether to run the web UI in read-only mode
      --log-errors     Whether to log errors
  -q, --query string   The query to open in the web UI bug list
      --repo strings   Additional repository path to serve (repeatable). The repo name is derived from its parent directory (e.g. /a/b/myorg/myrepo -> myorg/myrepo).
      --root string    Scan this directory for <org>/<repo>/.git siblings and register each as a repo. Multi-repo mode forces --read-only.
  -h, --help           help for webui
```

### SEE ALSO

* [git-bug](git-bug.md) - A bug tracker embedded in Git
