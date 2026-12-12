# Storage paths are confined by `os.Root`, not by inspecting the string

Every user-supplied storage path is resolved through an `os.Root` opened on the caller's Storage Space (or, for a folder share, on the shared folder), so what is checked is the target actually reached, including through symlinks. We deliberately do not reject paths just because they contain `..`: that treats one spelling of the problem, and a path such as `a/../b` that stays inside is harmless.

## Considered options

- Rejecting `..`, or a lexical check such as `filepath.IsLocal` before joining paths: a smaller change, but it does not follow symlinks and every new caller has to remember it.

## Consequences

Paths are still normalised (leading `/` stripped, then `path.Clean`) so that one file has one name for upload locks and share records. That step is not the security check, and the order matters: cleaning first would silently turn `/../x` into `/x`.

Building needs Go 1.25 or later.
