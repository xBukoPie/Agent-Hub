# Agent Hub — Master Design System

## Design read

Agent Hub is a Windows-first desktop AI workspace for developers and technically curious users. Its interface should feel like a focused, capable workbench: calm enough for long sessions, structured enough for complex workflows, and expressive without looking like a marketing landing page.

## Design direction

- **Product category:** Desktop productivity / developer tool / AI orchestration workspace.
- **Visual language:** Dark technical workspace with warm near-black foundations, deep forest surfaces, restrained chartreuse accents, and clear neutral typography.
- **Design intent:** Premium, purposeful, readable, and operational. Avoid generic AI gradients, decorative glass on every surface, excessive cards, and dashboard-like microtext.
- **Brand continuity:** Retain Agent Hub's existing lime/chartreuse identity, but use it as a deliberate action and focus color rather than a large-area background.
- **Framework:** Svelte 5 + TypeScript + Vite, custom CSS, Lucide Svelte icons.

## Color tokens

| Token | Value | Usage |
|---|---|---|
| Background | #0b100d | Application canvas |
| Surface | #111914 | Sidebar and base surfaces |
| Raised surface | #17211a | Cards and elevated panels |
| Hover surface | #202c23 | Interactive hover state |
| Border | #2a382e | Primary separators |
| Soft border | #202b24 | Subtle separators |
| Primary text | #edf3eb | Main content |
| Muted text | #a0ada2 | Secondary descriptions |
| Subtle text | #7d8b80 | Metadata only |
| Accent | #c7f36b | Primary actions, focus, selected state |
| Accent ink | #18210f | Text on accent surfaces |
| Mint | #a6dfbd | Knowledge / positive secondary state |
| Blue | #a8c9e9 | Technical secondary category |
| Amber | #e7c28a | Attention / third category |

Do not introduce violet or lavender as application brand colors. Third-party product icons may retain their own brand colors.

## Typography

- Use Segoe UI Variable / Segoe UI / Aptos as the native Windows-first interface stack.
- Default interface text is 14px with a 1.5 line-height.
- Main page headings use a clear 29–36px range; chat welcome headings may scale to 58px on wide screens.
- Secondary descriptions should normally remain 12–14px.
- Use Cascadia Code / Consolas only for technical metadata, shortcuts, and compact labels.
- Avoid using 8–10px text for important instructions, descriptions, or controls.

## Layout and components

- Persistent navigation rail: approximately 264px expanded, 78px collapsed.
- Top bar: approximately 66px high, with a predictable breadcrumb and global actions.
- Content should have a readable maximum width and responsive horizontal padding.
- Cards use consistent 11–17px radii, restrained borders, and clear surface contrast.
- Primary actions use the accent color; secondary actions use neutral outlined surfaces.
- Use Lucide icons consistently. Icon-only controls require accessible labels.
- Interactive targets should be comfortably sized; important controls should aim for at least 40px height.
- Keep status text explicit. Never imply a provider, agent, or integration is connected when it is only illustrative.

## Motion

- Use short 150–200ms transitions for hover, focus, and state changes.
- Small elevation changes may clarify clickable cards.
- Motion must communicate interaction, not decorate idle screens.
- Respect `prefers-reduced-motion` and the application's reduced-motion setting.

## Accessibility and responsive behavior

- Preserve visible keyboard focus.
- Maintain readable text contrast against dark surfaces.
- Support keyboard access for navigation, search, and dialogs.
- Avoid relying on color alone to communicate status.
- Prevent horizontal overflow at narrow widths; adapt grids and navigation for compact screens.
- Keep important text and control labels readable on mobile-sized windows.

## Current implementation note

This master document records the intended system for the UI prototype. The current refinement primarily updates shared CSS tokens, hierarchy, spacing, typography, surfaces, and responsive behavior. It does not add backend functionality or change the meaning of preview-only interactions.

## Review checklist

- [ ] Check at wide desktop, 1024px, 768px, and 390px widths.
- [ ] Verify keyboard focus and keyboard navigation.
- [ ] Verify reduced-motion behavior.
- [ ] Check text contrast and minimum readable sizes.
- [ ] Check each workspace for overflow, clipping, and inconsistent spacing.
- [ ] Run Svelte checks and production build.
- [ ] Launch the Wails desktop shell and inspect it in WebView2.
