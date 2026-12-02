# Family apps: delivery order

1. **Publish and share the existing Apps page.** Expose owner-only visibility through `Apps.Share`; publish the owner's selected apps, verify anonymous access, and use `/apps?author=ACCOUNT_ID` as the single family link. Public means listed; unlisted means anyone with a link. Neither shares account data or credits. Do not introduce another collection system for this use case.
2. **Individual learning progress.** Add parent-managed profiles, age/level preferences and per-person progress through shared Apps SDK contracts. Define device-local versus account-synced storage explicitly. A profile label alone must not grant access to an adult account.
3. **Learning Companion.** Replace the experimental Assistant app's duplicate general chat with a restricted learning agent. Spoken prompts, small activities and context from approved learning apps; separate tool permissions and parent-controlled spending. Ask Micro remains the general personal assistant.
4. **Shared household data.** Support explicit family membership and shared storage for Shopping List, routines and events. Sharing an app's URL must not silently share the creator's saved data.
5. **Additional apps.** Daily Routine, Tell the Time, and Drawing & Making, using the shared theme, speech and progress APIs.

Before advertising family pricing, implement the identities, usage attribution and spending controls it promises. Existing individual/group billing remains unchanged.
