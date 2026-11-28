# pr-radar

One table for the pull requests you have open in other people's repositories, with the ones that need you on top.

```
$ pr-radar
STATUS     PULL REQUEST      AGE   CHECKS    REVIEW             TITLE
needs you  acme/tool#412     3d    failure   changes requested  Handle empty input in the parser
           -> changes requested, checks failing
waiting    getsops/sops#2360 54m   success   review required    Return an error instead of panicking when unsetting a list …
```

When you contribute upstream, answers arrive by e-mail and are easy to miss. A reviewer asks for a change, CI goes red after a rebase, a merge conflict appears. `pr-radar` asks GitHub once and sorts by what you have to do.

## Useful if you

- send pull requests to several projects and the replies get lost among other mail
- want to know in one look which of them is waiting for you
- maintain a habit of following up on your open contributions

## Intent

`pr-radar` is read-only. It does not comment, rebase or merge anything, and it never reads review text.

## Status

| Status | Meaning |
|---|---|
| `needs you` | changes were requested, checks fail, or there is a merge conflict. The reason is printed under the row. |
| `ready` | approved and checks are green, waiting for a maintainer to merge |
| `draft` | marked as draft, nothing failing |
| `waiting` | the ball is with the maintainers |

Within each group the most recently updated pull request comes first.

## Build

```bash
git clone https://github.com/xEstiwen/pr-radar.git
cd pr-radar
go build -o pr-radar ./cmd/pr-radar
```

A token is read from `GITHUB_TOKEN`, `GH_TOKEN`, or `gh auth token`. It needs access to read your pull requests, which a normal `gh auth login` token has.

## Usage

```bash
pr-radar          # pull requests in repositories you do not own
pr-radar -all     # include your own repositories
pr-radar -json
```

It makes a single GraphQL request per run, so it is safe to call often, and it only reads.

## Limits

- Only the 100 most recently updated open pull requests are listed.
- `checks` is GitHub's combined status of the latest commit. It shows `none` when no check ran, which also happens when a first-time contributor's workflows are waiting for a maintainer to approve them.
- It does not read review comments. A reviewer's question without a formal "changes requested" shows up as `waiting`.
- `gh pr status` and `gh search prs --author @me` show parts of this. This tool adds the ordering and the reasons in one view.

## Development

```bash
go test ./...
golangci-lint run
```

## Contributing

Bug reports and pull requests are welcome. For anything bigger than a fix, open an issue first so we can agree on the direction. Run `go test ./...` and `golangci-lint run` before sending a change, and add a test for the behaviour you touched.

## License

MIT
