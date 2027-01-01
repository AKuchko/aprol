import { SessionGate } from './features/auth/SessionGate'
import { HomePage } from './pages/HomePage'

export default function App() {
  return (
    <SessionGate>
      <HomePage />
    </SessionGate>
  )
}
