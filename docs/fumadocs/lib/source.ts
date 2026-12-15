import { docs } from 'collections/server';
import { loader } from 'fumadocs-core/source';
import { lucideIconsPlugin } from 'fumadocs-core/source/lucide-icons';
import { docsContentRoute, docsImageRoute, docsRoute } from './shared';
import { i18n } from './i18n';

// See https://fumadocs.dev/docs/headless/source-api for more info
export const source = loader({
  baseUrl: docsRoute,
  source: docs.toFumadocsSource(),
  i18n,
  plugins: [lucideIconsPlugin()],
});

const basePath = process.env.GITHUB_PAGES === 'true' ? '/mihosh' : '';

type Page = (typeof source)['$inferPage'];

export function localizedParams(route: (page: Page) => { segments: string[] }) {
  return i18n.languages.flatMap((lang) =>
    source.getPages(lang).flatMap((page) => {
      const slug = route(page).segments;
      // Preserve links published before the language was part of the route.
      return lang === i18n.defaultLanguage ? [{ slug }, { slug: slug.slice(1) }] : [{ slug }];
    }),
  );
}

export function getAssetPage(slug: string[], filename: string) {
  if (slug.at(-1) !== filename) return;
  const localized = i18n.languages.includes(slug[0]);
  const lang = localized ? slug[0] : i18n.defaultLanguage;
  return source.getPage(slug.slice(localized ? 1 : 0, -1), lang);
}

export function getPageImage(page: Page) {
  const segments = [page.locale ?? i18n.defaultLanguage, ...page.slugs, 'image.png'];

  return {
    segments,
    url: `${basePath}${docsImageRoute}/${segments.join('/')}`,
  };
}

export function getPageMarkdownUrl(page: Page) {
  const segments = [page.locale ?? i18n.defaultLanguage, ...page.slugs, 'content.md'];

  return {
    segments,
    url: `${basePath}${docsContentRoute}/${segments.join('/')}`,
  };
}

export async function getLLMText(page: Page) {
  const processed = await page.data.getText('processed');

  return `# ${page.data.title} (${page.url})

${processed}`;
}
