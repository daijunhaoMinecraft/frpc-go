const DOMAIN_PATTERN =
  /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/i

const LABEL_PATTERN = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i

export function normalizeDomain(value: string): string {
  return value.trim().toLowerCase().replace(/\.$/, '')
}

export function isValidDomain(value: string): boolean {
  const normalized = normalizeDomain(value)
  return normalized.length <= 253 && DOMAIN_PATTERN.test(normalized)
}

export function isValidSubdomain(value: string): boolean {
  const normalized = value.trim()
  if (normalized === '' || normalized === '@') {
    return true
  }
  return normalized.split('.').every((label) => LABEL_PATTERN.test(label))
}

export function buildHostname(domain: string, subdomain: string): string {
  const base = normalizeDomain(domain)
  const sub = subdomain.trim().toLowerCase().replace(/\.$/, '')
  if (sub === '' || sub === '@') {
    return base
  }
  return `${sub}.${base}`
}
