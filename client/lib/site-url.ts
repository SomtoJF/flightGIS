function parseSiteUrl(value: string | undefined): URL | undefined {
  if (!value?.trim()) return;

  try {
    const url = new URL(value.trim());
    if (url.protocol === "https:" && url.href === `${url.origin}/`) {
      return url;
    }
  } catch {
    return undefined;
  }
}

export const siteUrl = parseSiteUrl(process.env.SITE_URL);
