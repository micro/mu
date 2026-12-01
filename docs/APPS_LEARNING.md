# Learning activities in apps

`mu.learning` is automatically injected into sandboxed apps. No imports are
needed. It supplies local, accessible controls, not a separate agent or service.

```js
const controls = mu.learning.mount(document.getElementById('help'), {
  retry: () => resetQuestion(),
  next: () => nextQuestion()
});
mu.learning.set({
  level: 'Year 1',
  instruction: 'Build the word cat.',
  hints: [{text: 'Start with c.', target: 'letter-c'}]
});
// Record an attempt without storing a child's answer.
mu.learning.attempt();
// When removing this view:
controls.destroy();
```

Mount controls once, above the activity. Call `set` whenever the question or
level changes: it resets attempts, hints, highlighting and pending speech.
Targets are IDs within the sandbox document, never selectors or HTML.
`stop()` cancels speech. `snapshot()` returns a bounded copy of the current
instruction, level, hint text and attempt count. It does not include targets,
answers, account details or earlier activities. Nothing is persisted or sent.

Instructions are limited to 4,000 characters, level labels to 80 and hints to
eight entries of 1,000 characters. Activities own answers and progression.
Age/year labels are suggestions, never access controls or attainment scores.

Read-aloud is explicit browser speech synthesis, with a readable fallback when
unavailable. Device voices can use an online provider; it is not guaranteed
on-device. There is no microphone or autoplay. Use this for prose and hints,
not phoneme pronunciation; individual sounds need checked recordings.

This first SDK layer makes no agent calls. Do not wire it to `mu.agent` for a
child: that API grants the general assistant's capabilities. A future learning
assistant must enforce limited context and tools on the server before the SDK
can offer an Ask action. Activity metadata alone never grants permissions.

Run `node --test service/apps/static/learning.test.cjs` for control lifecycle,
speech fallback, stale callbacks, bounded snapshots and highlight tests.
