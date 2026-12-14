import '@fontsource-variable/space-grotesk'
import './style.css'
import { mount } from 'svelte'
import App from './App.svelte'
import { installQuickScroll } from './quickScroll.js'

installQuickScroll()
mount(App, { target: document.getElementById('app')! })
