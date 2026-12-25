# Studio project

The current source is in `index.html`. Keep existing inline code or move it into
`style.css` and `main.js`. The builder inserts nonempty files at the end of
the head and body respectively. Keep assets inline. Use Node 20 or newer.

1. Run `node build.mjs` and inspect `dist.html`. Features that call Micro require the host app sandbox.
2. Run `git init -b main`, then `git add .` and `git commit -m "Import from Studio"`.
3. Add a private remote you control and push your branch.
4. To update the original app, set MU_URL to your server origin without a trailing slash,
   MU_APP to the internal slug in app.json and MU_TOKEN to an owner write token scoped to the Apps service.
   Run `node build.mjs --deploy` only from reviewed, trusted code. This updates the live app
   immediately and keeps its visibility, pricing and history. Check Studio for newer edits first.

For GitHub deployment, review deploy.yml.example and move it to .github/workflows/deploy.yml.
Protect main and the production environment, configure MU_URL and MU_APP as environment
variables and MU_TOKEN as an environment secret. Keep credentials outside the repository.
A push to main runs the build and updates the app. Revert via Studio Versions or deploy
a previous commit. Studio edits do not automatically push back into this repository.
