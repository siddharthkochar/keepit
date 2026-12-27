import { mount } from 'svelte';
import App from './components/App.svelte';
import './app.css';
import { session } from './lib/session.svelte';

mount(App, { target: document.getElementById('app')! });
void session.boot();

if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  addEventListener('load', () => void navigator.serviceWorker.register('/sw.js').catch(() => {}));
}
