import { createRoot } from 'react-dom/client'
import { App } from './App'
import { ApiClient } from './api/client'
import './styles.css'

const rootElement = document.getElementById('root')
if (!rootElement) {
  throw new Error('Root element #root was not found')
}

createRoot(rootElement).render(<App client={new ApiClient()} />)
