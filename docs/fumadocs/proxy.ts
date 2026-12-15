import { NextRequest, NextResponse } from 'next/server';
import { isMarkdownPreferred, rewritePath } from 'fumadocs-core/negotiation';
import { docsContentRoute, docsRoute } from '@/lib/shared';
import { createI18nMiddleware } from 'fumadocs-core/i18n/middleware';
import { i18n } from '@/lib/i18n';

const { rewrite: rewriteDocs } = rewritePath(
  `${docsRoute}{/*path}`,
  `${docsContentRoute}{/*path}/content.md`,
);
const { rewrite: rewriteSuffix } = rewritePath(
  `${docsRoute}{/*path}.md`,
  `${docsContentRoute}{/*path}/content.md`,
);

const i18nMiddleware = createI18nMiddleware(i18n);

export default function middleware(request: NextRequest, event: any) {
  const path = request.nextUrl.pathname;
  const locale = i18n.languages.find((lang) => path.startsWith(`/${lang}/docs`));
  const docsPath = locale ? path.slice(locale.length + 1) : path;
  const asset = (result: string) =>
    locale ? result.replace(docsContentRoute, `${docsContentRoute}/${locale}`) : result;
  const result = rewriteSuffix(docsPath);
  if (result) {
    return NextResponse.rewrite(new URL(asset(result), request.nextUrl));
  }

  if (isMarkdownPreferred(request)) {
    const result = rewriteDocs(docsPath);

    if (result) {
      return NextResponse.rewrite(new URL(asset(result), request.nextUrl));
    }
  }

  return i18nMiddleware(request, event);
}

export const config = {
  // Matcher ignoring `/_next/` and `/api/`
  matcher: ['/((?!api|_next/static|_next/image|favicon.ico).*)'],
};
