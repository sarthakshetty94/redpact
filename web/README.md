# Redpact web

Run `npm ci` and `npm run dev` from this directory. The dashboard reads the local runtime through same-origin `/api/v1` endpoints. The Pages stories and the hosted demo (`npm run build:demo`) show the same app on the examples in `src/components/app/sample-data.ts`. All of them use the shadcn Nova preset, Radix primitives, and a contrast-adjusted [Cuelark Linear theme](https://ui.cuelark.com/themes/linear) in `src/index.css`.

Use `npx shadcn add <component>` to add official components. For a community component, check the source license and assets for permission to modify and redistribute them, then use the registry's install URL with `npx shadcn add <url>`. Keep required attribution and use the shared theme tokens.

Run `npm run storybook` here to browse the [local catalog](http://127.0.0.1:6006). The theme toolbar switches between light and dark. The [component manifest](http://127.0.0.1:6006/manifests/components.json) exposes component metadata and usage examples for coding tools. The [story index](http://127.0.0.1:6006/index.json) lists individual previews.

`src/components/app/catalog/` holds only stories, their tests and screens that exist only in Storybook, such as proposals. App code never imports from it: when the app starts using a screen, move its component up to `src/components/app/` and leave the story in `catalog/`.

Keep typed `*.stories.tsx` examples beside their components with a `component` reference and the `autodocs` tag. Reuse the stories in Vitest with `composeStories`. Run `npm run build-storybook` to generate the standalone catalog in `storybook-static/`.
