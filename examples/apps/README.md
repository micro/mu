# Learning Companion

`learning-companion.html` is the source for the hosted Assistant app. Its built-in maths, words, stories and curiosity activities require no account or model. Speech uses the browser's speech synthesis.

## Restricted online questions

`await mu.learn(question, age)` accepts ages 3–10 and returns `{answer, activity}`. The activity is one of `none`, `maths`, `words`, or `stories`; apps must map it to trusted local components, never generated markup or executable code.

The parent frame asks for confirmation on each question. The server requires a session, CSRF and account credits. Each request makes a fresh model call with a fixed learning policy and no account history, retrieval or tools, followed by a separate review call. A failed review never releases the draft. This uses the agent-operation credit charge; both model calls are inside that operation. Provider processing still applies to questions, so the UI asks users not to enter personal information.

This is supervised learning, not a child profile or an account lock. The confirmation is not verified parental consent. An age selector is not an identity boundary. A child using an adult's signed-in browser can still navigate elsewhere on Micro. For independent built-in activities, share the public app in a signed-out browser.

## Validation and remaining work

Unit tests cover fixed policy/context isolation, blocked or failed reviews, authentication, CSRF and age validation. These use injected model responses; they do not establish real-model safety. Before expanding online use, exercise the deployed model with elementary questions, prompt injection, personal-data requests, unsafe activities and distress/body-safety questions, and review both false positives and inappropriate replies. Model review is fallible.

Next steps are child profiles with enforced navigation/data/credit permissions, a shared family app library, and explicitly allowlisted cross-app activities. Arbitrary embeds and generated games are not enabled here.
