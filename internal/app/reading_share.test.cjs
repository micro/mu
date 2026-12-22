const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const source = require('node:fs').readFileSync(__dirname + '/html/mu.js', 'utf8')
  .split('// Share public reading links')[1].split('// Device controls')[0];
const url = 'https://example.org/blog/post?id=42';

async function click(share, clipboard) {
  let handle, reset, manual;
  const button = {dataset: {url: '/blog/post?id=42'}, textContent: 'Share'};
  vm.runInNewContext('//' + source, {
    document: {addEventListener(name, fn) { handle = fn; }},
    navigator: {share, clipboard}, URL, location: {href: 'https://example.org/blog'},
    window: {prompt(label, value) { manual = value; }},
    clearTimeout() {}, setTimeout(fn) { reset = fn; }
  });
  await handle({target: {closest: sel => sel === '[data-reading-share]' && button}});
  return {button, manual, reset};
}

test('native share passes the public URL and cancellation does not copy', async () => {
  let shared;
  const success = await click(data => { shared = data.url; });
  assert.equal(shared, url);
  assert.equal(success.manual, undefined);
  const cancelled = await click(async () => { throw {name: 'AbortError'}; });
  assert.equal(cancelled.manual, undefined);
});
test('copy gives visible feedback with or without native sharing', async () => {
  for (const share of [undefined, async () => { throw Error('denied'); }]) {
    let copied;
    const result = await click(share, {writeText(value) { copied = value; }});
    assert.equal(copied, url);
    assert.equal(result.button.textContent, 'Copied');
    result.reset();
    assert.equal(result.button.textContent, 'Share');
  }
});
test('manual copy works without clipboard permission or support', async () => {
  for (const clipboard of [undefined, {async writeText() { throw Error('denied'); }}]) {
    assert.equal((await click(undefined, clipboard)).manual, url);
  }
});
