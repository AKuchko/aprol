export type User = { id: string; username: string; role: 'admin' }

function isUser(value: unknown): value is User {
  return typeof value === 'object' && value !== null &&
    'id' in value && typeof value.id === 'string' &&
    'username' in value && typeof value.username === 'string' &&
    'role' in value && value.role === 'admin'
}

export async function session(action: 'login' | 'logout' | 'me', credentials?: FormData) {
  const response = await fetch('/api/v1/auth/' + action, {
    method: action === 'me' ? 'GET' : 'POST',
    headers: credentials ? { 'Content-Type': 'application/json' } : {},
    body: credentials ? JSON.stringify(Object.fromEntries(credentials)) : undefined,
    signal: AbortSignal.timeout(10000),
  })

  if (response.status === 401) return null
  if (response.status === 429) throw new Error('Слишком много попыток. Подождите минуту.')
  if (action === 'logout' && response.status === 204) return null

  if (response.ok) {
    const data: unknown = await response.json()
    if (isUser(data)) return data
  }

  throw new Error('Сервис авторизации недоступен.')
}
