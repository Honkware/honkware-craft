# lilskil Rules

Load `router` once per session (skip re-reading after compaction if summarized) and route tasks across six skills backed by the zero-dependency `lilskil` Go CLI:

1. **`lean` (`lilskil orient|map|filter|profile`):** Prefer 1-turn compound ops (`orient`, `map --bundle/--slices/--diff-impact`), batch parallel reads, never `sleep`-poll tasks/CI, slice files `>250` lines (`>500` mandatory; pin `--outline` after `>=3` reads), bound searches, wrap verbose suites with `lilskil filter`, and firewall `>12K`-token sweeps in subagents.
2. **`stack` (`lilskil probe`):** When stack or deps are unspecified, probe with `lilskil probe --repo .`, score on 6 Pareto axes, audit legacy deps (`--audit-deps`), and respect explicit choices/manifests first.
3. **`craft` (`lilskil calibrate|audit|schedule|check`):** Calibrate once, run the zero-turn `<thought>` SOTA tournament, pair non-trivial code with oracle tests, avoid AI prose/AST tells, sync remote tags before bumps, calibrate `README.md` to peers, and pass `lilskil audit --repo . --since auto --strict` before finishing.
4. **`ui` (`lilskil palette|ui-gate`):** Lock `Surface Intent x Aesthetic Register` + `DESIGN.md`, synthesize OKLCH + APCA/WCAG tokens, and pass `lilskil ui-gate --strict` across `1440,768,390,320`.
5. **`recon` (`lilskil pulse|knitter`):** Gather live multi-source ground truth without bypassing anti-bot/CAPTCHA gates, prefer authorized local CLIs/bots first, and verify primary artifacts before citing.
6. **`bench` (`lilskil bench`):** Activate on open-ended speed/memory/LOC/algorithm tasks with an oracle; measure `roofline --measure-bw`, verify via interleaved A/B `bench` + `loc --strict-no-test-drop`, and report honest deltas.
