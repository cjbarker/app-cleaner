# app-cleaner

## Quick use

```sh
# Remove apps and services unused for 90+ days, high-confidence recommendations only.
# Covers apt, snap and flatpak; each removal still asks you to confirm.
app-cleaner --min-confidence high --script | sh
```

To see what would be removed first, run `app-cleaner --min-confidence high`.
For more options, see [Removing packages](#removing-packages).

Finds installed Linux applications and services that haven't been used for a
given continuous period and that no other installed software depends on, and
recommends removing them. It never removes anything itself.

Supports apt/dpkg, snap and flatpak (Debian and Ubuntu).

## Build

Requires Go 1.22 or later. There are no third-party dependencies.

```sh
make              # format check, vet, test, then build bin/app-cleaner
make build        # just build
make install      # install into ~/go/bin
make run ARGS="--all --verbose"
make help         # list all targets
```

Without make: `go build -o bin/app-cleaner ./cmd/app-cleaner`.

### Release binaries

`make release` cross-compiles static, stripped binaries into `dist/` and
writes `dist/SHA256SUMS`. Binaries are named
`app-cleaner-<version>-<os>-<arch>`. The version comes from `git describe`,
or set it with `make release VERSION=1.0.0`.

The default platforms are Linux on amd64, arm64, armv7, 386, riscv64 and
ppc64le. To choose others:

```sh
make release PLATFORMS="linux/amd64 linux/arm64"
```

Only Linux is supported, because the tool reads dpkg, snap, flatpak, systemd
and `/proc`. macOS, Windows and the BSDs don't build.

## Test

```sh
make test         # unit tests
make cover        # with coverage; writes coverage.out
make check        # gofmt check, go vet and tests, as CI would run them
```

The unit tests use fixed input (dpkg-query output, snap.yaml,
recently-used.xbel, systemctl output) and don't touch the system. To check
results against a real machine, run the tool with `--all --verbose` and read
the evidence listed for each package.

## Usage

```sh
bin/app-cleaner                     # candidates unused 90 days or more
bin/app-cleaner --unused-for 6m     # d, w, m (30d) or y (365d)
bin/app-cleaner --all --verbose     # every package, with its evidence
bin/app-cleaner --script > rm.sh    # removal script to review and edit
bin/app-cleaner --json
sudo bin/app-cleaner                # include every user's history
```

| Flag | Default | Meaning |
|---|---|---|
| `--unused-for` | `90d` | Minimum continuous time unused (`d`, `w`, `m`, `y`) |
| `--sources` | `apt,snap,flatpak` | Package sources to check |
| `--all` | off | List every package, not only removal candidates |
| `--verbose` | off | Show the evidence behind each verdict |
| `--min-confidence` | `low` | Only recommend removals with at least this confidence: `low`, `medium`, `high` |
| `--exclude` | | Comma-separated names or globs never to recommend this run, e.g. `'wine*,lib*'` |
| `--keep-file` | `~/.config/app-cleaner/keep` | Packages never to recommend, every run |
| `--json` | off | Print the full report as JSON |
| `--script` | off | Print a removal shell script instead of the report |
| `--list` | off | Print removal candidates as tab-separated lines |
| `--no-journal` | off | Skip journal lookups (faster, less service history) |
| `--version` | | Print the version and exit |

`--json`, `--script` and `--list` can't be combined.

## Removing packages

app-cleaner never removes anything itself. Narrow down what it recommends,
generate a script, review it, then run it.

### 1. Narrow the recommendations

The filters apply to every output: the table, `--json`, `--script` and
`--list`.

```sh
app-cleaner --min-confidence high            # strongest evidence only
app-cleaner --exclude 'wine*,steam*'         # spare some packages this run
app-cleaner --sources snap,flatpak           # one package manager at a time
app-cleaner --unused-for 1y                  # only things unused for a year
```

For packages you always want to keep, use the [keep list](#keep-list)
instead of `--exclude`.

Excluding a package also keeps anything it depends on. Say `libfoo` is only
needed by `foo`, and both are unused: both are recommended, but excluding
`foo` drops `libfoo` too, because removing `libfoo` would take `foo` with it.
`--min-confidence` gives the same guarantee. A package recommended because
only other candidates need it never has higher confidence than those
candidates.

### 2. Generate and review a removal script

```sh
app-cleaner --min-confidence medium --exclude 'wine*' --script > remove.sh
less remove.sh           # delete any line for a package you want to keep
sh remove.sh
```

Or skip the review and pipe it straight in:

```sh
app-cleaner --min-confidence medium --exclude 'wine*' --script | sh
```

The script uses the right commands for each package manager. Each line
ends with a comment giving the reason and confidence. An abridged example:

```sh
# apt packages
sudo apt-get remove ninja-build </dev/tty  # not used since installed or updated 318d ago, low confidence
sudo apt-get autoremove </dev/tty

# snaps
sudo snap remove reversit </dev/tty  # never used since installed 318d ago, low confidence
sudo snap remove gnome-3-28-1804 </dev/tty  # only required by removal candidates reversit, low confidence
sudo snap remove core18 </dev/tty  # only required by removal candidates gnome-3-28-1804, reversit, low confidence

# flatpaks
sudo flatpak uninstall --system org.example.App </dev/tty  # ...
flatpak uninstall --user org.example.Other </dev/tty  # ...
flatpak uninstall --unused </dev/tty
```

Snaps are removed in dependency order: apps, then the content snaps they
used, then base snaps. snapd refuses to remove a runtime while another snap
still uses it.

There is one command per package, with no `-y`, so apt still shows what
it will remove and asks first. The script stops at the first command that
fails or that you decline (`set -e`).

Each command reads its input from your terminal (`</dev/tty`). That's what
makes `| sh` safe: without it, apt's "Do you want to continue?" prompt would
read the rest of the piped script as its answer and abort. It also means
the script needs a terminal. Run from cron or without one, it stops before
removing anything:

```
app-cleaner: run this from a terminal so removals can be confirmed
```

### Other tools: `--list` and `--json`

`--list` prints one tab-separated line per removal candidate, with no
header and no warnings (warnings only appear in the table output). It's
meant for `grep`, `awk` and `cut`:

```
source  name           scope   confidence  days unused  reason
apt     dialog         -       high        317          last used 317d ago (/usr/bin/dialog read)
flatpak org.foo.App    system  medium      200          last used 200d ago (wrote ...)
```

Fields are source, name, scope (flatpak `system` or `user`, otherwise `-`),
confidence, days unused (`-` for shared runtimes) and reason.

```sh
# apt candidates unused for over 200 days
app-cleaner --list --sources apt | awk -F'\t' '$5 > 200 {print $2}'

# Remove high-confidence apt candidates with xargs (apt only, see below).
# -o keeps your terminal attached so apt can ask before removing; -r skips an empty list.
app-cleaner --list --min-confidence high --sources apt | cut -f2 | xargs -r -o sudo apt-get remove
```

`--json` has the full report, including packages that weren't recommended
and the evidence behind each verdict:

```sh
app-cleaner --json | jq -r '.results[] | select(.verdict == "remove") | .package.name'
```

If you pipe names from `--list` or `--json` into `apt-get remove`
yourself, you lose what the script handles for you: `autoremove`, the
order snaps must be removed in, and flatpak `--user`/`--system`. Prefer
filtering with the flags above and using `--script`.

## What is checked

- **apt**: only manually installed packages (`apt-mark showmanual`).
  Auto-installed dependencies are left to `apt autoremove`; the report lists
  what that would take with the candidates.
- **snap**: every app snap. Bases and content snaps (shared runtimes) are
  recommended only once no remaining snap uses them.
- **flatpak**: apps only; the script ends with `flatpak uninstall --unused`
  for runtimes.

Services are judged through the package that ships them: a running service
means the package is in use.

## How "last used" is worked out

Each piece of evidence means "nothing is known to have used this package
after time T". A package is recommended when the latest T across all of its
evidence is older than `--unused-for`.

| Evidence | Source | Confidence |
|---|---|---|
| Running now | `/proc` exe, cmdline and snap/flatpak cgroup scopes; active systemd services | decisive |
| Executable read | access time of the package's binaries | high |
| Opened a file | `~/.local/share/recently-used.xbel` | high |
| Service activity | systemd activation times; last journal entry | high |
| Other file read | access time of libraries and data files | medium |
| App wrote data | newest file in `~/snap/<name>`, `/var/snap/<name>`, `~/.var/app/<id>` | medium |
| Never run | snap or flatpak with no data directory since install | medium |

A package also counts as used when the auto-installed packages that would be
removed along with it (via autoremove) are used. For metapackages, the direct
dependencies' executables count too.

When dpkg installs or upgrades a file it sets the file's access time to
the install time. A file whose access time hasn't moved past its change time
hasn't been read since it was written; that gives the start of the window,
not a use. So a package upgraded 5 days ago and not used since is
"too-new" (not enough history), not "used".

### Limits

- Access times need `relatime` or `strictatime` mounts. Files on `noatime`
  or read-only mounts are skipped, and the report warns about them.
- Anything that reads every file (backups, antivirus, indexers) makes
  packages look used. The tool then recommends too little rather than too
  much, and it warns when most executables were read in the last 48 hours.
- Without root, only your home directory is checked, so snap and flatpak
  verdicts get lower confidence.
- Journal history depends on journald retention.

## Verdicts

`remove`, `unknown` (no evidence), `too-new`, `required` (another package
hard-depends on it), `used`, `in-use`, `protected`.

A package is protected if it is Essential, has priority required or
important, is a kernel, firmware, bootloader, core system, networking or
desktop-session package, or is a hard dependency of a distro metapackage
(`ubuntu-desktop`, `ubuntu-minimal`, …). It is also protected if it matches
your keep list. A package that is only required by other removal candidates
is recommended along with them.

## Keep list

`~/.config/app-cleaner/keep` (or `--keep-file`): one package name or glob
per line, `#` for comments. Under sudo, the invoking user's file is used.

```
steam-installer
wine*      # keep for the occasional game
```
