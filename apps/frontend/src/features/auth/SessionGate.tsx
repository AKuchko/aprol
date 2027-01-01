import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { session, type User } from './session'
import './session.css'

export function SessionGate({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [busy, setBusy] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    session('me')
      .then(value => { if (active) setUser(value) })
      .catch(() => { if (active) setError('Не удалось проверить сессию. Проверьте подключение к серверу.') })
      .finally(() => { if (active) setBusy(false) })
    return () => { active = false }
  }, [])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return

    setError('')
    setBusy(true)
    try {
      const current = user
        ? await session('logout')
        : await session('login', new FormData(event.currentTarget))
      if (!user && !current) setError('Неверный логин или пароль.')
      setUser(current)
    } catch (reason) {
      setError(reason instanceof Error && reason.constructor === Error
        ? reason.message : 'Нет связи с сервером. Повторите попытку.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <form className={user ? 'session-bar' : 'login'} onSubmit={submit}>
        {user ? <span>{user.username}</span> : (
          <>
            <strong>APROL</strong>
            <h1>Вход в терминал</h1>
            <label>Логин<input name="username" autoComplete="username" required /></label>
            <label>Пароль<input type="password" name="password" autoComplete="current-password" required /></label>
          </>
        )}
        {error && <span role="alert">{error}</span>}
        <button disabled={busy}>{busy ? 'Подождите…' : user ? 'Выйти' : 'Войти'}</button>
      </form>
      {user && children}
    </>
  )
}
