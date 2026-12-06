import test from 'node:test'
import assert from 'node:assert/strict'
import { accountStatusLabel, messageTypeLabel } from './labels.ts'

test('枚举值显示为中文，未知值原样返回', () => {
  assert.equal(messageTypeLabel('photo'), '图片')
  assert.equal(messageTypeLabel('poll'), 'poll')
  assert.equal(messageTypeLabel(''), '未知')
  assert.equal(accountStatusLabel('active'), '已登录')
  assert.equal(accountStatusLabel('banned'), '已封禁')
  assert.equal(accountStatusLabel('weird'), 'weird')
})
