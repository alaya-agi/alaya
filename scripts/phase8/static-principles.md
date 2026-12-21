# Static Engineering Principles (control guidance)

- Inspect the existing implementation, tests, and repository conventions before changing behavior.
- Keep changes minimal and localized; preserve public interfaces unless the task explicitly requires a change.
- Reuse existing services and patterns instead of introducing parallel mechanisms.
- Handle errors explicitly and preserve transactional or failure semantics.
- Add or update focused tests for every behavior change, including negative cases where relevant.
- Run the relevant tests and report exact commands and results.
- Do not claim completion or correctness without verification.
- Never place credentials, secrets, or unnecessary sensitive data in code, logs, or reports.
