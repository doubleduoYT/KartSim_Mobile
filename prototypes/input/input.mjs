export function createInput() {
  const pointers = new Map()

  return {
    press(pointerId, action) {
      pointers.set(pointerId, action)
    },
    release(pointerId) {
      pointers.delete(pointerId)
    },
    reset() {
      pointers.clear()
    },
    read(gamepad) {
      const held = new Set(pointers.values())
      const axis = gamepad?.axes[0] ?? 0
      const pressed = (index) => gamepad?.buttons[index]?.pressed === true
      const left = held.has('left') || pressed(14) || axis < -0.25
      const right = held.has('right') || pressed(15) || axis > 0.25

      return {
        steer: Number(right) - Number(left),
        accelerate: held.has('accelerate') || pressed(7),
        brake: held.has('brake') || pressed(6),
        drift: held.has('drift') || pressed(0),
      }
    },
  }
}
