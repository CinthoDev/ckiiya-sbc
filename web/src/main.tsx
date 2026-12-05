import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App'

const saved = localStorage.getItem('sbc-theme')
// Dark is the default; light only when the user chose it.
document.documentElement.dataset.theme = saved === 'light' ? 'light' : 'dark'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
