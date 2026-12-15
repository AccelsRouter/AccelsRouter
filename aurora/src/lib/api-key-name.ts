export const API_KEY_NAME_MAX_LENGTH = 50

// Disallow control characters (including newlines/tabs) and unsafe special
// punctuation while preserving spaces, CJK/Unicode, and common naming symbols.
// eslint-disable-next-line no-control-regex
const INVALID_API_KEY_NAME_RE = /[\u0000-\u001F\u007F<>"'`\\]/

export const API_KEY_NAME_INVALID_CHARS_MSG =
  'Name cannot contain control characters or < > " \' ` \\'

export function hasInvalidApiKeyNameChars(value: string): boolean {
  return INVALID_API_KEY_NAME_RE.test(value)
}

export function getApiKeyNameError(
  raw: string,
  maxLen = API_KEY_NAME_MAX_LENGTH
): string | null {
  const trimmed = raw.trim()
  if (trimmed.length === 0) return 'Please enter a name'
  if ([...trimmed].length > maxLen) {
    return maxLen === 64
      ? 'Name must be 64 characters or fewer'
      : 'Name must be 50 characters or fewer'
  }
  if (hasInvalidApiKeyNameChars(trimmed)) {
    return API_KEY_NAME_INVALID_CHARS_MSG
  }
  return null
}
