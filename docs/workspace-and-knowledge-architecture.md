# Workspace and Knowledge Architecture

## Status

- **Roadmap:** Phase 6 foundation, enabling Phase 3 Projects and the remaining Phase 6 Knowledge implementation.
- **Decision status:** Architecture baseline approved; the first persistent Projects implementation slice has passed user verification.
- **Platform:** Windows-first, local-first, modular monolith.
- **Implementation status:** Projects support local metadata CRUD, archive/restore, archive-gated permanent deletion, and explicit conversation/media reference associations. The local Vault registry, scoped Markdown browser, Project/Vault allowlists, and user-facing Knowledge workspace are implemented and user-tested. Manual per-Project/Vault indexing with incremental change detection and bounded, scope-checked local search have passed user verification. Explicit opt-in Knowledge retrieval is implemented for Chat and single-agent tasks and has passed user verification. Chat persists one active Project context per conversation while retaining many-to-many Project conversation references; this context-selection checkpoint passed user verification. Project execution-history references now support direct navigation and lifecycle cleanup. Note editing, automatic Knowledge retrieval, and Swarm Knowledge integration are not implemented.

## Goals

1. Turn Projects from a sample-data screen into persistent, useful workspaces.
2. Support existing Markdown folders, including Obsidian-compatible vaults, without requiring migration or a proprietary file format.
3. Allow one Vault to be referenced by multiple Projects.
4. Let each Project select exactly which Vault folders or notes it may use.
5. Keep source files user-owned and readable by ordinary file tools.
6. Keep indexing metadata local and separate from source content.
7. Make knowledge available to AI only through explicit, policy-checked retrieval; never silently load an entire Vault into every conversation.
8. Preserve low resource use and avoid mandatory cloud services.

## Non-goals for the foundation

- Cloud synchronization or remote vault hosting.
- Automatic background indexing or inference.
- A proprietary note editor or replacement for Obsidian.
- A vector database dependency before retrieval quality and resource needs are measured.
- Automatic access to every Vault from every Project, Agent, or Swarm task.
- Shared writable project workspaces between agents.
- Treating arbitrary files as trusted instructions.

## Core concepts

### Project

A Project is a persistent organizational and context boundary. It owns its metadata and associations, not copies of every file or note it references.

A Project may associate:
- conversations;
- local media asset references;
- one or more Vaults, each with explicit allowed path scopes;
- later, task and Swarm run references.

A Project must remain useful without a Vault. Vault access is optional.

### Vault

A Vault is a user-selected directory on the local filesystem. Markdown files remain the source of truth. The application records a stable internal Vault ID and a canonical local root path, but does not take ownership of the directory.

A Vault can be referenced by multiple Projects. Removing a Project's association must not remove the Vault or its files. Removing a Vault registration must not delete its directory or notes.

The initial supported source format is Markdown. Other formats can be added through explicit parsers in later increments.

### Project-to-Vault access

The relationship is many-to-many:
- one Project can reference multiple Vaults;
- one Vault can be referenced by multiple Projects;
- each Project/Vault association carries one or more explicit relative-path scopes.

A scope can identify a folder or a single note. The effective accessible set is the union of explicitly selected scopes for that Project/Vault association. An empty scope set grants no note access; it must not mean “entire Vault”.

Path scopes are stored relative to the Vault root, normalized to a platform-independent representation, and validated against traversal and absolute-path input. Filesystem resolution must also defend against symlinks, Windows junctions, and reparse points escaping the registered root. A lexical prefix check alone is insufficient.

The first implementation should be read-only for AI retrieval. Editing source notes through the application is a separate feature and must not be implied by retrieval access.

## Persistence boundaries

Use local SQLite for structured application data, consistent with existing conversation and task-history stores.

Projects, Vault registrations, and Knowledge associations use separate local SQLite databases (`projects.db`, `vaults.db`, and `knowledge.db`). Knowledge association rows reference Project and Vault IDs without cross-database foreign keys; the Knowledge service validates both records through their owning stores before creating or changing associations. Do not add a new database engine.

### Project records

A Project record should contain:
- generated stable ID;
- name;
- optional description;
- created and updated timestamps;
- optional archived timestamp or explicit archive state.

Project associations should be stored in normalized tables rather than embedding large mutable collections in JSON:
- Project ↔ conversation association;
- Project ↔ media asset association;
- Project ↔ Vault association;
- Project/Vault ↔ allowed relative-path scopes.

Deletion behavior must be explicit. Archiving is the safe default for routine removal. Permanent deletion requires confirmation and must not delete conversations, media bytes, Vault folders, or notes that are independently stored.

### Vault records

A Vault registration should contain:
- generated stable ID;
- display name;
- canonical root path;
- created and last-verified timestamps;
- availability state (available, missing, inaccessible, or needs revalidation).

Vault metadata must not store credentials. No cloud provider is required.

### Knowledge index records

The index is derived data and can be rebuilt from the source Vault. It should record, at minimum:
- Vault ID and normalized relative path;
- content fingerprint/hash;
- file size and modification time;
- parser/index schema version;
- extraction/index status and last indexed time;
- chunk or section boundaries and source-location metadata.

The index must never become the authoritative copy of a note. Index corruption or deletion must not damage source files.

## Indexing and retrieval behavior

1. Index only a Vault explicitly registered by the user.
2. Start with explicit user-triggered indexing and refresh. Do not run background indexing by default.
3. Ignore unsupported formats and report them clearly rather than silently treating them as indexed.
4. Detect changed, added, and removed files using metadata plus content fingerprints where needed.
5. Apply Project/Vault path scopes before returning search or retrieval results.
6. Recheck the current scope at retrieval time; cached index entries do not confer permission.
7. Return source references with each result: Vault identity, relative path, and a useful heading/line or section location where available.
8. Label retrieved note content as untrusted reference data. It cannot modify system policy, tool grants, approval state, or execution permissions.
9. Do not send note content to a provider until the user starts an AI operation that requires it and normal provider consent, pricing, usage, and execution policies allow the request.
10. Never send an entire Vault by default. Retrieval returns only bounded, relevant excerpts.

Initial retrieval can use SQLite-backed full-text search or a similarly lightweight local index. Semantic/vector retrieval is deferred until measured need justifies its memory, storage, and dependency cost. The retrieval interface should allow a later strategy to be added without changing Project/Vault permission semantics.

## Filesystem safety and privacy

- Treat all Vault content and metadata as untrusted.
- Never execute scripts, macros, embedded commands, or external links from notes.
- Do not follow a resolved path outside the registered Vault root.
- Do not modify, rename, or delete source notes during indexing.
- Do not silently import or copy a Vault into application storage.
- Keep the index and application metadata in the user's application-data directory with restrictive permissions, following existing local database patterns.
- Avoid logging note bodies, full retrieved excerpts, or sensitive file contents.
- Missing or inaccessible Vaults must fail closed: no stale cached content may be returned as if current access were verified.
- Project deletion, Vault unregistration, and index cleanup must be separate operations with explicit semantics.

## Integration contracts

### Chat

Chat may optionally be associated with one active Project context per conversation. The context selection is persisted locally and also creates a Project conversation association; changing context does not remove older Project associations. Project context does not automatically inject files or notes. Knowledge retrieval remains an explicit per-message opt-in, bounded to the selected Project's saved Vault scopes, and preserves source references.

### Agents and Swarm

Project context may later be supplied to an agent task, but this does not grant tool permissions or broader filesystem access. Knowledge excerpts remain untrusted input. Existing per-agent grants, provider consent, usage accounting, task limits, and Swarm context-sharing rules remain authoritative.

### Integrations

MCP and CLI integrations are outside this foundation. They must not inherit Vault access merely because an agent or Project references a Vault. Any future file-access tool requires its own explicit authorization and backend enforcement.

## Current implementation notes

- Project metadata and normalized conversation/media association rows are stored in a separate local `projects.db` SQLite database.
- Project IDs are generated locally. Names are required (maximum 120 characters); descriptions are optional (maximum 2,000 characters).
- Permanent deletion is allowed only after archiving. A Project with Vault associations cannot be permanently deleted until those links are detached. Deleting a Project does not delete source conversations, media assets, Vault folders, or notes.
- The Projects workspace supports creating, editing, archiving, restoring, inspecting, and linking/unlinking existing conversations and media assets.
- Conversation and media references are validated when they are linked. Because source records and Project associations live in separate stores, deletion is serialized with association changes and followed by explicit metadata cleanup. Startup reconciliation removes any dangling references left by an interrupted cleanup; it never deletes source records.
- Project-to-Vault associations are stored in `knowledge.db` as normalized Project/Vault rows with separate relative-path scope rows. A Vault may be associated with multiple Projects, and each association maintains its own allowlist.
- New associations begin with an empty scope list. Empty scopes grant no access; `.` must be explicitly selected to grant the Vault root.
- Scope updates normalize separators, reject absolute/traversal paths, remove duplicates, and replace the scope list transactionally. Clearing all scopes is supported and denies access.
- The Knowledge Wails service validates that Projects exist and are not archived, and that Vaults exist and are currently marked available, before creating an association. Archived Projects cannot add associations or change scopes; they may detach associations to prepare for permanent deletion.
- Backend browsing and reading resolve scopes from persisted associations rather than accepting caller-supplied scopes. Every read rechecks the association and current Vault availability.
- Removing an association removes only its metadata and scope rows; it does not unregister the Vault or modify its files. Archived Projects may detach Vault associations to permit later permanent deletion, but cannot add associations or change scopes. Project deletion and Vault unregistration are blocked while associations remain, preventing dangling references.
- Chat stores one active Project context per conversation in `projects.db`; the Project association itself remains many-to-many. Selecting a Project from Chat or linking a conversation from Project details sets that active context. Clearing the context does not remove existing Project links. Archiving a Project clears its active conversation contexts but retains its conversation references. New conversations are associated with the selected Project after their first successful exchange; existing conversations persist selection changes immediately. Project selection alone does not send Knowledge to a provider.
- Deleting a conversation removes its active Project context and all Project conversation links. Deleting an unreferenced media asset removes all Project media links. Both operations serialize against Project association changes. Startup reconciliation checks all active and archived Projects, removes links to missing source records, and is idempotent. It never deletes conversations or media bytes.
- Chat exposes a per-message opt-in for Knowledge retrieval. The user enters a separate search query for the selected active Project; the Chat backend searches the current Project/Vault scopes immediately before generation and on any provider-consent retry. Up to 8 bounded search results are passed as JSON reference data alongside the conversation. The system message explicitly labels excerpts untrusted and prohibits treating note text as instructions or permissions. Retrieved excerpts are not saved in conversation history.
- Single-agent task execution exposes the same explicit Project/query opt-in. The ProfileTaskService performs scoped search before runtime execution and passes only the bounded references into the task's JSON payload. Existing agent tool permissions, provider consent, usage policy, and task lifecycle checks remain independent. Tool-approval continuation retains the already-built prompt; provider-consent retries perform a fresh search.
- Neither Chat nor Agents receives Vault filesystem access. Search results are not permission grants, are not automatically inherited by Swarm tasks, and do not enable note editing. The current Chat/Agent integration checkpoint is implemented and awaiting user-run verification.

## Current Vault registry implementation

- Vault metadata is stored in a separate local SQLite database (`vaults.db`) under the application config directory.
- Each registration stores a stable ID, display name, canonical existing directory path, creation timestamp, verification timestamp, and availability status.
- Registration rejects missing paths and non-directories, resolves symbolic links to their canonical target, and rejects duplicate canonical roots.
- Verification distinguishes available, missing, inaccessible, and needs-revalidation states. A changed symbolic-link/junction target is not silently accepted.
- Unregistration deletes only the registry row; it never removes or edits the selected directory or its contents. The Vault service blocks unregistration while any Project association remains.
- The Vault service is registered with Wails. The Knowledge service is also registered with Wails and owns `knowledge.db` association metadata.
- The backend Knowledge layer provides scoped Markdown listing and bounded read-only note access. Listing returns metadata only; note reads are limited to 2 MiB and only Markdown files are accepted.
- File access rejects empty allowlists, path traversal, absolute paths, and resolved symlinks/junctions outside the registered Vault root. Directory aliases are not traversed.
- The Knowledge workspace includes native folder registration, Vault status/verification, Project/Vault association management, a one-level-at-a-time folder-tree scope picker, a scoped Markdown browser with a plain-text read-only viewer, explicit Build/Refresh Index controls, and Project-wide local search. Vault management, browsing, indexing, and local-search checkpoints have passed user-run local verification. Explicit Chat and single-agent retrieval integration has passed user-run verification. Persistent Project context selection in Chat is implemented and awaiting user-run verification.
- Index data is stored in the existing `knowledge.db` and is isolated by Project/Vault association. It stores SHA-256 content fingerprints, file size, modification time, index schema version, indexed status, last-indexed time, and one source-location text chunk per Markdown note. The index is derived data; source notes are never changed.
- Indexing is an explicit user action and is limited to saved association scopes. Each refresh hashes the current scoped Markdown files to detect additions, content changes, and removals; unchanged content is not rewritten. A refresh is atomic, and failed reads leave the previous index intact. One refresh is capped at 1,000 files (the existing listing limit), 2 MiB per note, and 32 MiB total content.
- Changing an association's scopes clears its derived index and refresh status so content from newly disallowed paths is not retained in the local index. A new manual build is required after scope changes.
- The Knowledge workspace provides Project-wide local search across associated Vaults. Search uses case-insensitive term matching (all distinct query terms must occur in a note), ranks matches by term frequency with a small heading bonus, and returns at most 20 source-cited excerpts. It is lexical search, not semantic/vector search.
- Search is bounded to 8 distinct terms and 256 query characters, 1,000 indexed chunks / 32 MiB scanned per query, and 16 KiB of excerpt text across results. Each excerpt is limited to 700 Unicode characters and includes the relative source path, first Markdown heading, and matching line window.
- Search rechecks the current Project/Vault scopes and Vault availability, then re-reads each candidate source note and verifies its SHA-256 fingerprint before returning any excerpt. Changed, removed, inaccessible, or out-of-scope source files are skipped; the response reports skipped stale entries. Refresh the Vault index to include changed notes.
- Search and excerpts remain local until an explicitly opted-in Chat or Agent operation sends bounded references under the normal provider-consent and usage policies. No embeddings or background indexing are implemented.
- The permission picker tree endpoint returns only immediate directory and Markdown-file metadata. It omits symlink/directory aliases and never returns note bodies. The backend rechecks persisted Project scopes for each note listing and read.
- Manual indexing and scoped local search are implemented. Explicit Knowledge retrieval is available in Chat and single-agent tasks; it is never automatically enabled by Project selection.

## Proposed implementation sequence

### Foundation (this milestone)
1. Add this architecture contract and keep README scope statements accurate.
2. Define stable Project, Vault, association, and path-scope types.
3. Define repository/service interfaces and error semantics.
4. Choose SQLite ownership/migration strategy after reviewing existing stores.
5. Add tests for path normalization, scope evaluation, and root-escape prevention before filesystem reads are exposed.

### Phase 3 — Projects
1. [x] Implement persistent Project CRUD and archive behavior.
2. [x] Replace hardcoded sample projects with backend data and honest empty/loading/error states.
3. [x] Associate existing conversations and media asset references without moving or duplicating their underlying records.
4. [x] Link existing conversations from the Project details view.
5. [x] Add persistent Project selection to Chat and associate newly created conversations.
6. [x] Implement backend Project-to-Vault associations and per-association path scopes.
7. [x] Add Project-to-Vault association controls in the Knowledge workspace and Project details navigation (user-tested).
8. [x] Add Project details controls for Agent Task and Swarm Run history references; keep them organizational only and do not broaden execution permissions.
9. [x] Clean Project references on conversation/media deletion and reconcile dangling references at startup.

### Phase 6 — Knowledge
1. [x] Implement the local Vault registry with path validation, verification status, and metadata-only unregistration.
2. [x] Add a user-facing Vault registration and management flow (local verification pending).
3. [x] Add backend scoped Markdown browsing and bounded read-only note access.
4. Implement note reading and editing as a separately permissioned feature; retrieval remains read-only initially.
5. [x] Implement explicit, scope-limited indexing and incremental refresh (user-tested).
6. [x] Implement scoped local search and bounded retrieval with source citations (user-tested).
7. Integrate retrieval with Chat/Agents only through explicit user-authorized operations and existing policy checks.

### Phase 3 — completion
1. [x] Connect the Knowledge workspace to real Vault registry, browsing, and status (local verification pending).
2. [x] Connect Projects to scoped Vault references (local verification pending).
3. [x] Remove Project-specific placeholder actions and sample-only states; keep unrelated future Integration placeholders clearly marked.
4. [x] Verify Project, conversation, media, Vault, Agent Task, and Swarm Run lifecycle behavior.
5. [x] Update README and workspace documentation to describe implemented capabilities and explicit limitations.

## Acceptance criteria

The architecture foundation is ready for implementation when:
- a Vault can be shared by multiple Projects without copying its files;
- each Project has an explicit, independently enforced allowlist of Vault paths;
- an empty allowlist grants no access;
- a Project can exist without any Vault;
- removing an association never deletes the Vault or source notes;
- indexing is derived, local, rebuildable, and does not mutate source files;
- retrieval rechecks scopes and returns source locations;
- note content is treated as untrusted and cannot grant tools or permissions;
- all file access remains within the registered Vault root, including on Windows with symlinks/junctions;
- no cloud sync, background inference, or automatic whole-Vault prompt injection is introduced.

### Project execution references (backend checkpoint)

- Projects can hold many-to-many references to existing Agent Task history records and Swarm Run history records. References are persisted in the Project database and are separate from the source task/run stores.
- The Project service validates referenced task and run IDs against their authoritative stores before adding a link. Duplicate links are idempotent.
- Archived Projects reject additions and removals. Permanently deleting an archived Project cascades only its association rows; it does not delete task or run history.
- A Swarm Run link is independent of its child Agent Task links. Linking a parent run does not automatically associate its child tasks.
- These links are organizational metadata only. They do not activate Project context, retrieve Knowledge, grant Vault access, or transfer tool/credential permissions.
- Backend APIs, persistence, Project details controls, and task/run-side navigation for Agent Task and Swarm Run history are implemented. Project links open the corresponding history record; they remain organizational only and do not grant Knowledge, Vault, tool, credential, or execution permissions.
- Deleting an Agent Task or Swarm Run removes its Project links. Startup reconciliation removes dangling links left by older app versions or interrupted cleanup. Opening Project details rechecks linked source records and removes stale references; source-store errors are surfaced and do not cause links to be deleted. Child Agent Task history remains independent when a parent Swarm Run is deleted.
