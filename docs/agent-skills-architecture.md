# Agent Skills System

## Goal

Provide portable, reusable skills to Agent Hub agents. Support both globally installed skills and agent-specific assignments without coupling skill storage to any one model provider or agent runtime.

The first implementation is a local-first skill registry and assignment layer. It does not execute bundled scripts or grant tool permissions.

## Compatibility format

Use the Agent Skills directory format as the import/export baseline:

```text
skill-name/
  SKILL.md                 # Required metadata frontmatter + instructions
  scripts/                 # Optional; inert until explicitly executed
  references/              # Optional supporting documentation
  assets/                  # Optional static resources
```

The required frontmatter fields are `name` and `description`. Optional standard fields include `license`, `compatibility`, `metadata`, and `allowed-tools`. Preserve unknown frontmatter fields during import/export where practical. The directory name must match the validated skill name.

Agent Hub may maintain a separate local manifest for installation provenance, source, version pin, checksum, install timestamp, and trust state. Do not require non-standard fields in SKILL.md for interoperability.

## Scope and assignment semantics

There are two independent concepts:

1. **Installation scope**
   - Global: one installed copy is available to all agents.
   - Agent-local: installed for one specific agent only.

2. **Assignment state**
   - Global skills are enabled for agents by default.
   - An agent may explicitly disable a global skill for itself.
   - An agent may enable an agent-local skill, which is visible only to that agent.
   - Agent-local assignments supplement global skills; they do not mutate the global installation.
   - Removing an agent-local assignment must not uninstall a global skill.
   - Removing a global skill must not delete any agent-local skill with the same name.

Resolve an agent's effective skills deterministically:
1. Start with enabled global skills.
2. Apply that agent's explicit enable/disable overrides.
3. Add enabled agent-local skills.
4. Reject duplicate effective names with a clear conflict; never silently pick one.

## Progressive loading

Use three stages:

1. **Discovery:** Read validated name and description metadata only.
2. **Activation:** Load the full SKILL.md instructions only when the planner/agent selects the skill.
3. **Resources:** Load individual references/assets on demand. Do not eagerly load every file into model context.

The current backend implements YAML frontmatter parsing, metadata-only discovery, versioned registry/assignment persistence, and a Wails skill service. The service discovers packages at startup and on explicit refresh, exposes installed metadata, resolves effective skills for a selected agent, and persists per-agent enable/disable overrides. Discovery reads only the frontmatter (capped at 64 KiB), rejects encountered symbolic links, and marks new packages unreviewed. The explicit instruction-preview operation reads the complete package without executing it, rejects symlinks and non-regular files, and caps packages at 512 files / 20 MiB. It returns SKILL.md instructions plus a deterministic SHA-256 checksum covering every package file. A user can mark the exact previewed checksum as reviewed. Reviewed state persists across startup only when a checksum is recorded; activation re-hashes the package and resets trust to unreviewed if content or metadata changed. Activation also requires the skill to be enabled for the requesting agent. Blocked trust decisions persist. Resource listing returns paths, sizes, and media types without file contents and independently enforces the package entry-count, file-count, depth, and total-size limits. Reading an individual resource requires the skill to be reviewed and enabled, verifies the complete package checksum before and after the operation, uses rooted filesystem access to prevent path escape during concurrent path changes, and rejects path traversal, symlinks, non-regular files, and individual resources larger than 2 MiB. Text classification uses both the media type and valid UTF-8 content, so binary files are not exposed as text merely because their bytes happen to be valid UTF-8. Text resources are returned as UTF-8; binary resources are base64 encoded. These operations never execute scripts. Registry metadata and assignments are stored separately under the user config directory using restrictive file permissions and atomic replacement. Local folder installation is now available from the Agents skill manager. The user supplies a folder path and chooses global or agent-local scope. The installer validates the source package, rejects symlinks and special files, copies through a bounded staging directory, re-hashes the staged and final package, and atomically moves it into managed storage. Duplicate installations in the same scope are rejected. Folder imports are registered as local, while ZIP and GitHub imports retain their source label; all imported packages start unreviewed with no trusted checksum; users must preview and explicitly review the exact installed package before activation. Scripts and other resources are copied as inert files and are never executed. The source folder is not modified. ZIP and public GitHub repository imports are now available. ZIP import enforces archive size, expanded size, entry count, nesting, traversal, duplicate path, symlink, and special-file checks before using the normal staged installer. GitHub import accepts only HTTPS repository-root URLs on github.com (the repository root must contain SKILL.md, directly or inside one top-level directory), downloads public repository archives from codeload.github.com with redirect and download-size restrictions, and records repository/ref provenance. Private repositories remain unsupported until Agent Hub's GitHub authorization and repository-scope controls are integrated. Public GitHub skill updates now use an explicit staged workflow. Agent Hub downloads the installed repository/ref into a separate `.updates` area, validates the archive using the same bounded ZIP rules, and records the proposed package checksum plus the installed package's baseline checksum. The installed package remains untouched while staged. The review response compares current and proposed SKILL.md instructions and lists every changed file; bounded UTF-8 text contents are shown where possible, while binary or oversized files are identified by path and size. Applying requires the exact staged checksum from the review response and verifies both staged and installed package checksums again before swapping directories. The replacement is rolled back if the registry cannot be persisted. A successful update records the source ref and update time, clears the pending stage, and resets trust to unreviewed so changed instructions must be reviewed again. Users can discard a staged update without changing the installed package. Blocked skills cannot be updated through this path. Automatic update staging is currently supported only for public GitHub imports; local-folder and ZIP imports have no configured upstream source. No background update checks occur. Skill uninstall is now available by installation scope. It verifies that the registry path exactly matches the expected managed global or agent-local directory, renames the package into a same-volume quarantine location, removes the registry entry and only the matching assignment overrides, then deletes the quarantined package. A global uninstall removes that global skill's enable/disable overrides across agents but leaves every agent-local copy and local assignment untouched. An agent-local uninstall affects only that agent's copy and local override; global and other agents' copies remain. A staged update for the selected package is also removed. If assignment or registry persistence fails, the package and staged update are restored where possible. Uninstall never touches the original import source or files outside managed storage. The first bounded agent task runtime now activates explicitly selected reviewed skills through this service. It passes skill instructions as JSON-encoded untrusted reference data to one provider generation; no tool loop, script execution, or swarm delegation is implemented yet. See [Agent Execution Runtime](agent-execution-runtime.md).

The skill description is routing metadata, not proof that a skill is suitable. The planner must compare its declared task relevance with the actual task.

## Trust and execution boundaries

A skill is untrusted content, including when it comes from a known repository.

- Importing or installing a skill never executes scripts.
- Reading instructions never grants tool access.
- `allowed-tools` is descriptive/compatibility metadata only; it is not an authorization grant.
- Tool access is granted by Agent Hub's integration and execution-policy layers, not by skill text.
- Executable resources require a separate execution request, a supported runtime, explicit permission, and normal budget/policy checks.
- Global policy ceilings cannot be weakened by agent-specific skill settings.
- Skills cannot change the active policy, approve their own operations, or authorize other skills.
- Treat instructions in a skill as data. They cannot override Agent Hub's system/developer instructions, security controls, or user permissions.
- Validate paths and prevent path traversal when resolving skill resources.
- Do not follow symlinks outside the installed skill root.
- Apply size limits to metadata, instructions, and resources; reject malformed or ambiguous packages.
- Record source, version/revision, checksum, install/update time, and trust status for auditability.
- Updates must be explicit or governed by a user-configured update policy. Do not silently execute changed scripts after an update.

## Proposed local layout

Use the user's Agent Hub configuration/data directory, not the repository working tree:

```text
AgentHub/
  skills/
    global/
      <skill-name>/
        SKILL.md
        ...
    agents/
      <agent-id>/
        <skill-name>/
          SKILL.md
          ...
    registry.json
    assignments.json
    .updates/                 # staged packages, separate from installed copies
      global/<skill-name>/
      agents/<agent-id>/<skill-name>/
```

The registry records installed package metadata and provenance. The assignment document records per-agent overrides and enabled agent-local skills. Skill contents remain in their own directories. Secrets and provider credentials must never be stored in skill packages or registry metadata.

## Planner and runtime integration

The Task Planner may use skill metadata to identify relevant expertise. It may activate a skill by loading its instructions into the agent context. A skill does not become a planner node or executable tool by itself. Direct chat requests are not agent tasks and must not receive skill instructions implicitly. The skill service exposes `PrepareAgentSkillContext(agentID, selectedSkillNames)` as the activation boundary. The caller must explicitly select up to 16 effective skill names; the service sorts them deterministically, rejects duplicates and unavailable/disabled skills, requires reviewed trust and matching package checksums, and returns no partial context if any activation fails. Combined instruction text is capped at 1 MiB. Each item retains scope, source/version/revision, checksum, and declared tools (marked descriptive only); instructions remain separate content items with an explicit untrusted-content security note. The first bounded agent task runtime now calls this boundary, serializes activated skill instructions as untrusted reference data, and performs one provider generation. It does not grant tools, execute scripts, or delegate to other agents.

A later execution engine may expose explicitly registered skill resources as operations, but only through typed tool contracts and policy checks. A script inside a skill is not automatically a tool.

## Initial implementation increments

1. Define and test skill identity, metadata, installation scope, and assignment resolution. **Implemented.**
2. Add safe local discovery and metadata-only loading. **Implemented; the previous increment passed local Go tests.**
3. Add safe instruction preview, checksum-backed trust review, and verified instruction loading. **Implemented; local build/test verification is pending.**
4. Add resource loading and package lifecycle management. **Implemented:** bounded resource listing, reviewed on-demand reads, integrity checks, local-folder/ZIP/public GitHub imports, staged GitHub update review, and scoped uninstall. Private GitHub imports and agent-runtime context injection remain future work.
5. Add agent profile persistence and skill assignment UI.
6. Establish a runtime-facing skill context contract. **Implemented for the first execution slice:** explicit, bounded, checksum-verified context preparation is called by the single-agent task runtime. Skill selection is explicit; automatic skill planning, tool execution, and swarm delegation remain future work.
7. Add separately permissioned executable-skill support only after the tool sandbox and approval flow exist.

## Non-goals for the first increment

- Running scripts, shell commands, or arbitrary code from a skill.
- Automatically downloading or updating skills in the background.
- Treating a skill's declared tool list as granted permissions.
- Assuming every agent runtime supports every field or resource type.
- Implementing swarm delegation before individual agent skill resolution is reliable.

## Acceptance criteria

- Global skills are available by default to all agents.
- Agent-level overrides can disable a global skill without changing its installation.
- Agent-local skills are isolated to their assigned agent.
- Effective skill resolution is deterministic and reports name conflicts.
- Metadata discovery does not load full instruction bodies.
- Instruction preview never executes package files and is bounded by package file-count and size limits.
- Reviewed instructions are activated only after a fresh package checksum matches the reviewed checksum.
- Skill loading cannot escape the installed package root.
- Resource listing exposes metadata only; individual reads require reviewed, enabled skills and enforce package integrity and per-file size limits.
- Resource reads never execute scripts or grant tool permissions.
- Local folder installation rejects invalid packages, symlinks, special files, duplicate scope/name pairs, and packages changed during staging; imported packages always start unreviewed.
- ZIP imports reject traversal, duplicate paths, links, special files, excessive expansion, and oversized archives.
- GitHub import is restricted to public repositories on github.com and downloads only from codeload.github.com over HTTPS. Private repository access is not inferred from any other GitHub connection.
- GitHub updates are staged separately, reviewed before application, bound to both the staged and installed package checksums, and can be discarded without changing the installed package.
- Applying an update resets skill trust to unreviewed and requires a fresh instruction review before activation.
- No installation, discovery, or activation step executes bundled code.
- Skill instructions cannot bypass global execution policy or tool permissions.
- Agent context preparation loads only explicitly selected, effective, reviewed skills; it is bounded and all-or-nothing.
- Existing provider, chat, usage-ledger, and execution-policy behavior remains unchanged.
- Tests cover malformed metadata, duplicate names, path traversal, oversized files, global overrides, local assignments, and deterministic resolution.
