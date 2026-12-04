---
name: mockups
description: How the Designer makes clickable static HTML mockups in requests/<slug>/mockups/ that match the project's existing style and components. Use when designing the screens of a request.
---

# Clickable HTML mockups

The client approves the request from the spec and these mockups, and Devs build from them. They must look like the real app and click through like it.

## First, read the app

- Find the project's UI code: its components, design tokens or theme (colors, fonts, spacing, radii), CSS framework, icons, and two or three screens close to the one you are drawing.
- Reuse what exists. Copy the real class names, colors and spacing into your CSS. Draw a new component only when the app has nothing like it, and say so in your report.
- For a project with no UI yet, pick a plain, consistent style (one font, a small color palette, a spacing scale) and write it down at the top of `mockups/styles.css`, so later requests reuse it.

## Files

Write into `requests/<slug>/mockups/` in the team folder:

- `index.html`: lists every screen and state with a link and one line on what it shows.
- One HTML file per screen or state: `list.html`, `list-empty.html`, `edit.html`, `edit-error.html`.
- `styles.css`: shared styles. Images or icons next to them.

## Rules

- Static HTML and CSS that open straight from disk (`file://`). No build step, no server. Inline small JavaScript only for clicks the design depends on (opening a menu, switching tabs).
- Clickable: every button and link that leads to another drawn screen links to it, so the client can walk each main flow from `index.html`.
- Real-looking content: plausible names, numbers and text in the app's voice. No lorem ipsum.
- Draw the states the spec names: empty, loading, error, no permission, long content.
- Label each screen with the acceptance criteria it shows (a small note under the page, outside the app frame), e.g. `Shows 1.1, 1.2`.
- Desktop width first; add a narrow-width version when the app is used on phones.

## Report

Give the PM the path of `index.html`, the list of screens, the components you reused and any you made new, and anything in the spec the mockups could not show or had to decide.
