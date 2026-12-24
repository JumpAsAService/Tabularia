// A body that takes its time to leave (a file), sent so that how much of it has gone is known:
// `fetch` does not say it in every browser, XMLHttpRequest does. What comes back, and what is thrown,
// have the shape `$fetch` gives them, so whoever calls (useApiClient) reads one kind of error.

export interface SendOptions {
  method?: string
  body?: FormData
  headers?: Record<string, string>
  signal?: AbortSignal
  /** how much has left, 0 to 1: the last one, 1, when all of it has and the answer is awaited */
  sent?: (share: number) => void
}

const read = (text: string) => { try { return JSON.parse(text) } catch { return undefined } }

export function sendForm<T>(url: string, { method = 'POST', body, headers = {}, signal, sent }: SendOptions, xhr = new XMLHttpRequest()): Promise<T> {
  return new Promise<T>((done, fail) => {
    const stop = () => xhr.abort()
    const over = (settle: () => void) => () => { signal?.removeEventListener('abort', stop); settle() }
    const aborted = () => fail(Object.assign(new Error('aborted'), { name: 'AbortError' }))
    if (signal?.aborted) return aborted()
    signal?.addEventListener('abort', stop)

    xhr.open(method, url)
    xhr.withCredentials = true
    for (const [name, value] of Object.entries(headers)) xhr.setRequestHeader(name, value)
    if (sent) {
      xhr.upload.onprogress = (e) => { if (e.lengthComputable && e.total && e.loaded < e.total) sent(e.loaded / e.total) }
      xhr.upload.onload = () => sent(1)
    }
    xhr.onload = over(() => {
      const data = read(xhr.responseText)
      if (xhr.status >= 200 && xhr.status < 300) return done(data as T)
      const said = `${xhr.status} ${xhr.statusText}`.trim()
      fail(Object.assign(new Error(said), { name: 'FetchError', data, status: xhr.status, statusCode: xhr.status, response: { status: xhr.status } }))
    })
    // no answer at all: the line was cut, or the server closed it
    xhr.onerror = over(() => fail(Object.assign(new Error('no answer'), { name: 'FetchError', cut: true })))
    xhr.onabort = over(aborted)
    xhr.send(body ?? null)
  })
}
