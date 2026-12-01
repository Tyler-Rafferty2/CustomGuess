// Feature flags. NEXT_PUBLIC_* values are baked in at build time, so changing
// one on Vercel needs a redeploy.

// While false, /daily still works for anyone who types the URL, but it is
// hidden: no nav link, no homepage card, no how-to-play section, not in the
// sitemap, and marked noindex. Set NEXT_PUBLIC_DAILY_PUBLIC=true to launch.
export const DAILY_PUBLIC = process.env.NEXT_PUBLIC_DAILY_PUBLIC === "true";
