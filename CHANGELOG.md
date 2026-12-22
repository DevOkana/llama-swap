# Changelog

Release notes are split into one file per release in the
[changelog/](changelog/) directory, named after the release tag,
for example [changelog/v271.md](changelog/v271.md).


## Unreleased

- Configure second-copy admission and idle unloading in the model editor. Models
  with `maxReplicas: 2` and an omitted queue threshold now use detected primary
  slots only until load and service timings are available, then use measured
  ETA savings. Explicit numeric values retain their meaning.
