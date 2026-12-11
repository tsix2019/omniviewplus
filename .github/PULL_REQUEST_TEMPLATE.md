## Summary

<!-- What does this change do, and why? Link the issue it closes, e.g. "Closes #123". -->

## Type of change

- [ ] Bug fix
- [ ] New feature
- [ ] Documentation
- [ ] Refactoring, tests or tooling

## How it was tested

<!-- Commands you ran and what you checked by hand. Name the platforms you tested on. -->

## Checklist

- [ ] The pull request title follows Conventional Commits (`feat:`, `fix:`, `docs:` ...).
- [ ] Tests cover the change, and `go vet ./...` and `go test ./...` pass.
- [ ] No new dependency was added, or the reason for it is explained above.
- [ ] `proto/openapi.yaml` is updated if a REST route or its payload changed.
- [ ] User-visible strings were added to both language files of the web panel.
- [ ] Documentation under `site/` is updated in English and Chinese if behaviour or configuration changed.
- [ ] `CHANGELOG.md` was not edited by hand.
- [ ] The change adds no way for the hub to run commands or access files on monitored machines.
