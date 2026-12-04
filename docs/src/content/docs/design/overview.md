---
title: The design system
description: How Centrum's interface looks, the principles behind it, and where its tokens and components live.
order: 0
code:
  - frontend/src/app.css
  - frontend/src/lib/styles/
  - frontend/src/lib/components/ui/
  - frontend/src/lib/components/domain/
  - frontend/src/routes/design/
---

Centrum's interface is dense, flat and keyboard first, with a light and a dark
theme. It should feel like an engineering workspace, not a security
dashboard, and takes Linear as its reference for look and interaction while
keeping its own identity. The main screen is a dense list that filters, like
Linear's issues, and the overview avoids decorative charts and cards.
These pages describe it as built, for whoever adds or changes a screen. How
the screens behave is on the [product](/product/overview/) pages.

## Principles

1. **Dense.** Body text is 13 px, list rows 36 px, and spacing follows a 4 px
   grid ([Space, shape and motion](/design/space-and-shape/)).
2. **Flat.** Only popovers and dialogs cast shadows. The shell is flush: the
   sidebar and the content share one background, split by the sidebar's 1 px
   border.
3. **Color comes from tokens only.** Every color is a semantic token with a
   light and a dark value. Tailwind's default palette is removed, so
   `bg-blue-500` doesn't exist ([Color](/design/color/)).
4. **A state has a shape.** Each progress state has its own glyph, not only
   its own color ([Icons](/design/icons/#glyphs-centrum-draws)).
5. **Keyboard first.** Every list moves with the keyboard, every important
   action is a palette command, and tooltips and menus show the keys
   ([Keyboard](/product/keyboard/)).
6. **Say what Centrum saw.** Words never claim an agent is running
   ([Wording](/design/wording/)).

## Where it lives

- `frontend/src/lib/styles/tokens.css` holds every color and shadow, for both
  themes. `frontend/src/app.css` maps them to Tailwind utilities in its
  `@theme inline` block, and sets the fonts, type scale, radii and animations.
  A new token goes into both themes in `tokens.css`, then into that block.
- `frontend/src/lib/components/ui/` is the generic kit, built on bits-ui
  primitives, which bring behavior and accessibility but no styling, so the
  look stays Centrum's; `components/domain/` holds Centrum's own display
  components, such as status badges; `components/shell/` holds the sidebar,
  page frames and logo. `frontend/README.md` lists them all.
- `/design` in the app shows every token and component in every state, on
  made-up data. It isn't in the navigation; the palette's Open design system
  goes there. Its top bar switches the theme, and `?theme=dark` or
  `?theme=light` does so on any page, without saving it.
