# Content safety

Micro should support useful, factual and compassionate discussion, without
facilitating gambling, sexualised or explicit content, self-harm, exploitation
or serious harm. A custom persona or an app must not override the shared
runtime policy. Distress calls for support, not instructions or encouragement.

The first runtime layer consists of:

- Shared policy on native agents and app generation, with a narrow local
  screen for explicit prohibited requests. Sensitive-topic candidates are
  reviewed by a tool-free request to the same selected model/provider, before
  the agent acts, before sensitive content-bearing tool actions and before
  releasing the final answer and associated typed presentation results. The reviewer must return exactly SAFE; failures
  and unclear results withhold the draft. If privacy filtering would obscure the material being reviewed, the action or presentation is withheld without exposing credentials. Text deltas stay internal until a
  final answer is available, while progress and tool status still stream.
  Anonymous demos retain their single-call bound.
- Image generation requires an exact positive prompt verdict from a
  text-only Atlas safety pass before the image request. Malformed verdicts,
  invalid input, prompts obscured by privacy filtering and provider failures stop generation.
- AI-created and AI-edited apps require a tool-free source review before
  saving or validating SDK calls. Queued build recovery preserves the result
  of the approval. New and modified manually supplied source, publication,
  forks, restores and catalogue updates have a local high-confidence content
  screen. A rejected wallet publication does not call settlement.
- Review failures return a safe message or an error, not the unreviewed
  material or a fabricated successful structured result.

These are **defence-in-depth, not proof of safety**. The topic and local
screens are limited, especially for other languages, obfuscation and
indirect multi-turn requests. A language model can misclassify a request.
Source review cannot inspect arbitrary JavaScript execution or remote media;
manual source only has the narrow local screen, not the generated-app
review. Existing apps are not automatically deleted or rewritten. Prompt
review does not inspect the actual generated image. External search and
imported correspondence are not guaranteed free of harmful material.

Next acceptance gates: a validated multilingual and adversarial safety
benchmark with regression fixtures; independent contextual moderation for
all exposed agent outputs and content-bearing actions, including alternate
agent/model paths; visual output review before delivering generated images;
a fail-safe hosted publication review for externally supplied app source
and runtime media, with an operator review path for no-model installations.
Avoid logging raw moderation content. Measure latency and provider cost;
preserve legitimate prevention, health, educational and news requests.
