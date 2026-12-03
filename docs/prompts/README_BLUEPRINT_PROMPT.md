# Project README — AI Generation Prompt

> **How to use this document:** Give this file to an AI assistant to generate a professional
> `README.md` for a backend (or similar) project. Tell it the project's name, one-line purpose,
> tech stack, main features, and primary endpoints; it should fill the template below using only
> facts you provide — **never invent features, tables, endpoints, versions or integrations.**
> If something is unknown, omit the row/section or leave a clearly-marked placeholder. Keep the
> tone professional and concise. This is a generic model; nothing here is tied to any one project.

---

## Output requirements

- Produce a single `README.md` in GitHub-flavoured Markdown.
- Open with a centered block: an `# <Project> Backend API` title, a one-sentence bold tagline,
  and a row of **badges** (language + version, framework, database, other key infra, license).
  Use shields.io-style badges; only include badges for technologies actually used.
- Include a **Table of Contents** linking to each section below.
- Use tables for structured data (tech stack, env vars summary, core tables, token types).
- Use fenced code blocks for directory trees, commands, and request/flow diagrams.
- **Do NOT include any decorative closing tagline** such as "Built with ❤️ …" or a flag/emoji
  sign-off. End the document at the License section (optionally preceded by Contributors).
- Do not include secrets or real credentials in examples — use placeholders.

---

## Required sections (in this order)

1. **Overview** — 2–4 short paragraphs: what the system is, who it serves, and the few core
   ideas that define it (as a short bulleted list of principles).

2. **Table of Contents** — anchor links to the sections that follow.

3. **Architecture** — one paragraph plus an ASCII flow diagram of the request path through the
   layers (e.g. Handler → Service → Repository → Database). State which package is the stable,
   dependency-free centre, and where dependencies are wired.

4. **Project Structure** — a fenced directory tree with a short inline comment per important
   folder/file. Reflect the real layout; do not list folders that don't exist.

5. **Tech Stack** — a table of `Layer | Technology | Purpose`, one row per real dependency.

6. **Key Features** — grouped under `###` subheadings (e.g. by domain area or capability), each
   with a short bullet list. Describe only implemented or clearly-planned features; mark planned
   ones as such.

7. **API Overview** — endpoints grouped by access level or role (e.g. Public / Authenticated /
   Admin), shown in fenced blocks as `METHOD  /path`. Note the common path prefix once. Point to
   the interactive API docs section rather than listing every endpoint exhaustively.

8. **Getting Started** — Prerequisites (with versions), then Installation as a numbered/commented
   command block (clone, install deps, copy env, run migrations, start dev server), then a
   Build-for-Production block.

9. **Environment Variables** — a commented `.env`-style block of the key settings, grouped by
   concern (app, database, cache, auth, integrations, email/branding). Use placeholders for
   secrets. Reference the full `.env.example` for the complete list.

10. **Database** — one paragraph on the database and migration tool, a `Core Tables` table
    (`Table | Description`), and the migration commands.

11. **Authentication** — one paragraph on the scheme, a token table (`Token | Expiry | Purpose`),
    how tokens are sent (header example), and how authorization is enforced (roles/permissions).
    Link to a dedicated auth doc if one exists.

12. **API Documentation** — how to reach the interactive docs (e.g. Swagger URL) and how to
    regenerate the spec.

13. **Development Workflow** — a command block of the project's task runner targets (build, run,
    dev/hot-reload, test, coverage, tidy, migrate, docs), followed by a short **Code Conventions**
    bullet list.

14. **Roadmap** — a phased bullet list; mark completed phases. Link to a detailed roadmap doc if
    one exists.

15. **Contributing** — a short paragraph on the contribution policy (open / invite-only /
    proprietary) and expectations (conventions, passing tests).

16. **Contributors** — a list of named contributors with their relevant links (e.g. LinkedIn,
    GitHub), when provided.

17. **License** — a one-line statement of the license.

---

## Style notes

- Prefer short sentences and scannable bullets over long prose.
- Keep every claim truthful to the provided facts; when unsure, omit rather than guess.
- Match version numbers and names exactly as given.
- Horizontal rules (`---`) between major sections are encouraged for readability.
- The document must read as finished and professional **without** any emoji sign-off or
  "built with love"-style closing line.
