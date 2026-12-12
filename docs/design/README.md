# Design captures

Design documents and QA reports are retained here. Generated design images and screenshots have been removed from Git history to keep clones small; `.gitignore` excludes new captures.

Image paths in the documents and historical QA reports name local capture outputs. The images are no longer bundled with the repository.

To generate captures after installing the project dependencies and any browser prerequisites:

- Component showcase: `bun run --cwd packages/ui capture`.
- README screenshots: `bun run capture:readme`.
- App screens: use the capture scripts under `apps/web/e2e/` with their documented fixture and server setup.

Keep generated captures locally or attach them to a review instead of committing them.
