// 随机用户名：去掉易混淆字符（0/o、1/l/i），用于首次创建管理员和修改用户名时一键生成。
const ALPHABET = 'abcdefghjkmnpqrstuvwxyz23456789'

export function randomUsername(length = 8, prefix = 'tg-'): string {
  const bytes = new Uint8Array(length)
  globalThis.crypto.getRandomValues(bytes)
  let out = prefix
  for (const b of bytes) out += ALPHABET[b % ALPHABET.length]
  return out
}
