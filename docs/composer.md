# hm composer

Execute composer command in container.

## Usage

```bash
hm composer [ARGUMENTS]
```

## Description

The `composer` command is used to launch a composer command on container.

```bash
hm composer [ install | update | ... ]
```

## Arguments
- `create-project` composer subcommand is unavailable. Use `hm create-project` 
- In Mac OS this command syncs host and container during process.

## On macOS

`install`, `update`, `require` and `remove` copy the host's `vendor` into the php container, run Composer there, then stop phpfpm, empty the host's `vendor` and copy the project back out: `vendor` first, then the rest of the project without it. The project's `.git` is never part of either copy.

If the copy back out fails and leaves the host's `vendor` empty, the error says so and how to get it back from the container:

```text
the host's vendor is empty; the container has it: hm copy-from-container vendor
```

Once phpfpm has been stopped for the copy back out, it is started again whatever happens next. When a step after the stop fails, that step's error is what is reported; if phpfpm could not be started again either, the way out says so and names `hm start`.
## Packages blocked by security advisories

Composer 2.10 does not load package versions affected by a security advisory. When that leaves the
dependencies unresolvable, `install`, `update`, `require` and `remove` end with exit code 2. hm
then runs the same command again with `--dry-run --no-interaction --no-scripts --no-ansi`, which
installs nothing, reads which advisories Composer named, and says how to accept them:

```text
Composer did not install packages affected by security advisories: PKSA-b567-hr8h-6y87
  → Read them at https://packagist.org/security-advisories/ first. To accept them in this project: hm exec composer config --json --merge policy.advisories.ignore-id '["PKSA-b567-hr8h-6y87"]', then repeat hm composer install
```

Nothing is accepted on your behalf: whether a project lives with an advisory is its own decision.
The exit code is still Composer's, and with `--json` the same refusal comes as an
`insecure_packages` envelope. Any other failure, or a dry run that cannot run, ends exactly as
before. The second resolution takes about as long as the first, and only happens after a failure.

`--merge` adds the ids to the ones already listed. A project that lists them as an object (each id
with its reason) gets `Cannot merge array and object` from Composer instead, and nothing changes:
add the ids to that object by hand.
