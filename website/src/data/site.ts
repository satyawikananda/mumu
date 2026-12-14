export const repository = 'https://github.com/satyawikananda/mumu'
export const VERSION = 'v0.2.0'

// Stable release page for the current macOS DMG and Windows amd64 assets.
// Update VERSION alongside each published release.
export const release: {
  macDownloadUrl: string
  windowsDownloadUrl: string
  version: string
} = {
  macDownloadUrl: `${repository}/releases/latest`,
  windowsDownloadUrl: `${repository}/releases/latest`,
  version: VERSION,
}
export const demoVideo: { src: string } = { src: '' }

export function isDownloadReady(url: string): boolean {
  try {
    const parsed = new URL(url)
    return (
      parsed.protocol === 'https:'
      && parsed.hostname === 'github.com'
      && parsed.pathname.startsWith('/satyawikananda/mumu/releases/')
    )
  }
  catch {
    return false
  }
}
