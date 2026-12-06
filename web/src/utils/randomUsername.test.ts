import test from 'node:test'
import assert from 'node:assert/strict'
import { randomUsername } from './randomUsername.ts'

test('randomUsername 生成合法且不固定的用户名', () => {
  const seen = new Set<string>()
  for (let i = 0; i < 50; i++) {
    const name = randomUsername()
    assert.match(name, /^tg-[a-z2-9]{8}$/)
    assert.doesNotMatch(name.slice(3), /[01ilo]/)
    seen.add(name)
  }
  assert.ok(seen.size > 45, '随机用户名不应频繁重复')
  assert.notEqual(randomUsername(), 'admin')
})
