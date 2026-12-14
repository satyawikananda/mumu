import assert from 'node:assert/strict'
import { it } from 'node:test'
import { isDownloadReady, release, VERSION } from '../src/data/site'
import { dictionaries, languages } from '../src/i18n'

function checkTranslation(reference: unknown, value: unknown, path: string) {
  if (typeof reference === 'string') {
    assert.equal(typeof value, 'string', path)
    assert.ok((value as string).trim(), `${path} must not be empty`)
    return
  }
  assert.ok(value && typeof value === 'object', path)
  if (Array.isArray(reference)) {
    assert.ok(Array.isArray(value), path)
    assert.equal(value.length, reference.length, `${path} must cover every control`)
    reference.forEach((item, index) => checkTranslation(item, value[index], `${path}.${index}`))
    return
  }
  for (const [key, item] of Object.entries(reference as Record<string, unknown>)) {
    checkTranslation(item, (value as Record<string, unknown>)[key], `${path}.${key}`)
  }
}

it('every published locale includes all content and accessible control labels', () => {
  assert.equal(new Set(languages.map(language => language.path)).size, 4)
  for (const language of languages) {
    checkTranslation(dictionaries.en, dictionaries[language.locale], language.locale)
  }
})

it('release links target the stable release page for v0.2.0', () => {
  assert.equal(VERSION, 'v0.2.0')
  assert.equal(release.version, 'v0.2.0')
  assert.equal(release.macDownloadUrl, 'https://github.com/satyawikananda/mumu/releases/latest')
  assert.equal(release.windowsDownloadUrl, 'https://github.com/satyawikananda/mumu/releases/latest')
  assert.equal(isDownloadReady(release.macDownloadUrl), true)
  assert.equal(isDownloadReady(release.windowsDownloadUrl), true)
})

it('downloads stay disabled until a GitHub release URL is configured', () => {
  for (const url of [
    '',
    '#download',
    '/mumu.dmg',
    'javascript:alert(1)',
    'http://github.com/satyawikananda/mumu/releases/latest',
    'https://example.com/releases/mumu-arm64.dmg',
    'https://github.com/satyawikananda/mumu/releases',
    'https://github.com/satyawikananda/mumu/releases/../../other',
    'https://github.com/satyawikananda/mumu/releases-evil/latest',
    'https://github.com/satyawikananda/other/releases/latest',
  ]) {
    assert.equal(isDownloadReady(url), false, url)
  }
  assert.equal(isDownloadReady('https://github.com/satyawikananda/mumu/releases/latest'), true)
  assert.equal(isDownloadReady('https://github.com/satyawikananda/mumu/releases/tag/v0.2.0'), true)
  assert.equal(isDownloadReady('https://github.com/satyawikananda/mumu/releases/download/v0.2.0/mumu-0.2.0-arm64.dmg'), true)
})
