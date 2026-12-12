import { createInput } from './input.mjs'

const input = createInput()
const output = document.querySelector('#state')

for (const button of document.querySelectorAll('[data-action]')) {
  button.addEventListener('pointerdown', (event) => {
    if (event.button !== 0) return

    button.setPointerCapture(event.pointerId)
    input.press(event.pointerId, button.dataset.action)
  })

  for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) {
    button.addEventListener(type, (event) => input.release(event.pointerId))
  }
}

window.addEventListener('blur', input.reset)
document.addEventListener('visibilitychange', input.reset)

let paused = false
window.addEventListener('probe-pause', () => {
  paused = true
  input.reset()
})
window.addEventListener('probe-resume', () => {
  paused = false
  input.reset()
})

function update() {
  const active = !paused && !document.hidden && document.hasFocus()
  const gamepad = active
    ? Array.from(navigator.getGamepads?.() ?? []).find((pad) => pad?.mapping === 'standard')
    : undefined
  const state = JSON.stringify(input.read(gamepad), null, 2)
  if (output.textContent !== state) output.textContent = state
  requestAnimationFrame(update)
}

requestAnimationFrame(update)
