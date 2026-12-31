import { marked } from 'marked'
import DOMPurify from 'dompurify'

const escapeHtml = (str) =>
  String(str || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')

const renderer = new marked.Renderer()
renderer.code = (codeOrToken, infostring) => {
  const rawCode = typeof codeOrToken === 'object' && codeOrToken !== null ? (codeOrToken.text || '') : String(codeOrToken || '')
  const rawLang = typeof codeOrToken === 'object' && codeOrToken !== null ? (codeOrToken.lang || '') : String(infostring || '')
  const lang = (rawLang || 'text').trim().split(/\s+/)[0].toLowerCase() || 'text'
  return `<div class="ops-code-block"><div class="ops-code-header"><span class="ops-code-lang">${escapeHtml(lang)}</span><button type="button" class="ops-code-copy" data-copy-code="1">复制</button></div><pre class="ops-code-pre"><code class="language-${escapeHtml(lang)}">${escapeHtml(rawCode)}</code></pre></div>`
}

export function renderOpsMarkdown(text) {
  if (!text) return ''
  const html = marked.parse(String(text), { renderer, breaks: true, gfm: true })
  return DOMPurify.sanitize(html, {
    ADD_ATTR: ['data-copy-code']
  })
}

export async function handleOpsCodeCopyClick(event, onSuccess) {
  const btn = event?.target?.closest?.('[data-copy-code]')
  if (!btn) return
  const block = btn.closest('.ops-code-block')
  const codeEl = block?.querySelector('pre code')
  const text = codeEl?.textContent || ''
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    const prev = btn.textContent
    btn.textContent = '已复制'
    btn.classList.add('is-copied')
    setTimeout(() => {
      btn.textContent = prev || '复制'
      btn.classList.remove('is-copied')
    }, 1600)
    if (typeof onSuccess === 'function') onSuccess()
  } catch {
    // ignore clipboard fallback
  }
}
