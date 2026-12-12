import assert from 'node:assert/strict'
import test from 'node:test'
import { createInput } from './input.mjs'

const neutral = { steer: 0, accelerate: false, brake: false, drift: false }

test('touch actions combine and release independently', () => {
  const input = createInput()
  input.press(1, 'left')
  input.press(2, 'accelerate')
  input.press(3, 'drift')
  assert.deepEqual(input.read(), { ...neutral, steer: -1, accelerate: true, drift: true })

  input.release(2)
  assert.deepEqual(input.read(), { ...neutral, steer: -1, drift: true })
  input.reset()
  assert.deepEqual(input.read(), neutral)
})

test('two touches can hold the same action and opposite steering cancels', () => {
  const input = createInput()
  input.press(1, 'left')
  input.press(2, 'left')
  input.press(3, 'right')
  input.release(1)
  assert.deepEqual(input.read(), neutral)

  input.release(3)
  assert.deepEqual(input.read(), { ...neutral, steer: -1 })
})

test('standard gamepad readings apply dead zone, buttons and disconnect', () => {
  const input = createInput()
  assert.deepEqual(input.read({ axes: [0.2], buttons: [] }), neutral)

  const buttons = [{ pressed: true }]
  buttons[6] = { pressed: true }
  buttons[7] = { pressed: true }
  assert.deepEqual(input.read({ axes: [0.6], buttons }), {
    steer: 1, accelerate: true, brake: true, drift: true,
  })
  assert.deepEqual(input.read(), neutral)
})
