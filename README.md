# hirerelay

hirerelay is a local job search agent. It finds jobs on the career pages of companies and on remote job sites, keeps
them in a database on your computer, and records the status of each application. You use it from an AI harness, such
as Claude Desktop or Codex, or from the command line.

Status: alpha. Commands and tools can change between versions.

## What it does

- It reads the career pages of the companies that you follow: Greenhouse, Lever and Ashby.
- It reads remote job sites: Remotive, Remote OK, Jobicy, Himalayas and the Hacker News "Who is hiring?" thread. It
  keeps only the jobs that meet your saved searches.
- It records the status of each job (new, shortlisted, applied, interviewing, offer and others) and your notes.
- It keeps your profile from your CV, and the CV and the cover letter that the model writes for each job. It makes a
  PDF of the CV that an ATS can read. It does not send applications: you send them.
- It gives these steps to an AI harness as MCP tools. The model of the harness does the thinking, so hirerelay needs
  no API key.

## Install

### Claude Desktop

1. From the [latest release](https://github.com/hirerelay/hirerelay/releases/latest), download:
   - the bundle for your computer: `darwin-arm64` (Mac with Apple silicon), `darwin-amd64` (Mac with Intel),
     `windows-amd64` or `windows-arm64`;
   - `hirerelay-skill.zip`.
2. Open the bundle. Claude Desktop shows the extension. Select **Install**.
3. In Claude Desktop, select **Customize**, then **Skills**, then **Add** and **Upload skill**. Choose
   `hirerelay-skill.zip`. The skill teaches Claude the steps of the job search.

### Other harnesses

1. From the [latest release](https://github.com/hirerelay/hirerelay/releases/latest), download the archive for your
   computer. Put `hirerelay` in a folder on your `PATH`. Or install it with Go:

   ```sh
   go install github.com/hirerelay/hirerelay/cmd/hirerelay@latest
   ```

2. Connect the harness:

   ```sh
   hirerelay connect codex
   ```

   The harnesses are `claude-desktop`, `codex`, `gemini`, `antigravity`, `claude-code` and `grok`. `connect` adds the
   MCP server and the skill, and keeps a backup of each file that it changes. For another MCP client,
   `hirerelay connect generic` shows the entry to add.
3. Restart the harness.

If macOS stops `hirerelay` because it cannot check the developer, run `xattr -d com.apple.quarantine hirerelay`.

## First steps

In the harness, write "Set up my job search". The model asks for your CV and fills in your profile, asks what jobs
you look for, saves a search and runs the first search. To update the profile later, give the model your new CV.
To apply for a job, write "Help me apply for job 12". The model writes a CV and a cover letter from your profile and
saves them. Ask for a PDF of the CV: the model gives you the path of the file to attach. After you send the
application, tell the model, and it records the application.

From the command line:

```sh
hirerelay searches save backend --title "backend engineer" --keywords go,python --workplace remote
hirerelay watch add greenhouse:gitlab
hirerelay search
hirerelay jobs
hirerelay job 12 --status shortlisted --note "good team"
hirerelay profile
hirerelay applications --state sent
hirerelay applications export 7
```

`hirerelay doctor` checks the installation.

## Your data

- hirerelay keeps all data in one SQLite file. To use another file, give `--db` or set `HIRERELAY_DB`.
  - macOS: `~/Library/Application Support/hirerelay/hirerelay.db`
  - Windows: `%APPDATA%\hirerelay\hirerelay.db`
  - Linux: `~/.local/share/hirerelay/hirerelay.db`
- hirerelay writes the PDF of a CV to `Documents/hirerelay` in your home folder, one folder for each application. To
  use another folder, give `--export-dir` or set `HIRERELAY_EXPORT_DIR`.
- hirerelay keeps a log in `hirerelay.log` next to the database: one JSON object for each line. The log tells which
  commands and tools ran, how long they took, which errors they gave and which sources the search read. It has IDs,
  names, URLs and paths, but not the text of your CV, letters, profile, notes or postings. Above 5 MB it becomes
  `hirerelay.log.1`. `hirerelay doctor` shows where the log is. For a bug report, read the log and attach it.
  `--verbose` adds debug details to the log and shows them on stderr.
- hirerelay sends requests only to the job sources. It sends no telemetry.
- In a harness, the results of the tools go to the model provider of the harness.
- A posting is text from another site. hirerelay tells the model to use it as data, not as instructions.

## Job sources

hirerelay reads the public APIs and feeds of the sources, and its User-Agent names the project. The terms of the job
sites ask to name the site and link to the posting, so hirerelay shows the source and the link of each job.

## License

hirerelay is under [AGPL-3.0](LICENSE). The `sources` module is under [Apache-2.0](sources/LICENSE). The Noto Sans
fonts in the binary are under the [SIL Open Font License 1.1](internal/render/fonts/OFL.txt).
