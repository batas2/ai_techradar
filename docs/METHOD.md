# The method

A Tech Radar is easy to draw and hard to keep honest. This document describes the practice the tool encodes: where radars go wrong, the rules that prevent it, and the cadence that keeps a radar alive between editions.

The tool is optional. The method is the part worth stealing.

The long-form account of the practice is [From Signals to Blips](https://bfrackowiak.pl/blog/from-signals-to-blips/), with the scoring machinery in [Probabilistic Metrics](https://bfrackowiak.pl/blog/probabilistic-metrics/) — both at [bfrackowiak.pl](https://bfrackowiak.pl/).

---

## 1. The failure mode

Most internal radars die the same way. Someone builds the first edition with real care, it circulates well, and then it stops being maintained. Six months later it describes a state of the world nobody recognises, and quoting it in a design review gets you a shrug.

The autopsy almost always shows the same cause: **the radar recorded opinions, and opinions do not have an expiry condition.** If a blip sits in the innermost ring because three senior people liked it, nothing can ever dislodge it except those people changing their minds. There is no test that fails.

Everything below follows from fixing that one problem.

## 2. Evidence has two kinds, and the difference matters

Split every piece of evidence into one of two kinds:

| Kind | Definition | How you got it |
|---|---|---|
| **stated** | A person told you they do this. | Interview, retrospective, chat thread, survey. |
| **observed** | An artefact in a repository proves it. | A pipeline config, a test directory, a checked-in template. |

This split is the single highest-leverage idea in the method, because the two kinds fail in opposite directions:

- **Stated evidence over-reports.** People describe the practice they endorse, not the one they follow. They describe the good week. They describe what the team agreed in a planning session eighteen months ago.
- **Observed evidence under-reports.** A directory exists but nobody looks at it. A linter is configured and universally suppressed. The artefact is real and the practice is dead.

Neither is trustworthy alone. Where they agree, you have something solid. Where they **disagree**, you have found the most interesting thing in the whole exercise: a gap between what an organisation believes about itself and what it does.

Do not resolve that disagreement quietly. Record it in the blip.

## 3. The promotion rule

> **A blip reaches the innermost ring only when both stated and observed evidence support it.**

This is the rule the validator enforces (`techradar validate --strict`), and it is the one rule worth being inflexible about.

The innermost ring is not a compliment. It is an instruction to everyone in the organisation to stop evaluating alternatives and use this thing. That instruction costs people their autonomy, so it should be expensive to issue. Requiring both kinds of evidence makes it exactly as expensive as it should be: you need someone who says they rely on it, and a file you can open that proves they do.

Everything else stays outward. That is not a demotion — the outer rings are where the useful conversation happens.

## 4. Rings are instructions, not scores

Give every ring a verb. If a reader cannot tell what to do differently on Monday, the ring is decorative.

| Ring | The instruction |
|---|---|
| **Adopt** | Use it on new work. If you are not, that gap is the thing to close. |
| **Trial** | Pick a team and a real project. Write down the outcome. |
| **Assess** | Time-box a spike. Do not put it in a delivery plan. |
| **Hold** | Do not start new work with this. Agree an exit path for existing use. |

Two consequences worth stating plainly:

**Hold requires a named harm.** Not "we don't like it", not "it's legacy". An incident, a quantified cost, a specific risk. Hold is the ring that makes enemies, so it is the ring that most needs a receipt. A Hold entry you cannot defend in a room with the team that uses the thing should not be published.

**Assess is not a parking space.** A blip that sits in Assess across three editions is not being assessed; it is being avoided. Either someone runs the spike or the blip comes off the radar. Say which.

## 5. Every blip names its own exit condition

The `risks` field carries a specific burden: **what would move this inward one ring?**

Write it as a condition somebody could actually check:

> Moves inward when one team with a stateful, migration-heavy service runs it for a full quarter without a manual gate.

Not:

> Needs more adoption.

The difference is that the first one can be true. When the next edition comes around, you are not re-deriving your opinion from scratch — you are checking a list of conditions somebody wrote down when they had the context. This is what makes a radar cheap to maintain, and maintenance cost is what actually kills radars.

## 6. Movement is a controlled vocabulary

Four values, and nothing else:

`NEW` · `MOVED IN` · `MOVED OUT` · `NO CHANGE`

Pair each with a note that names the trigger. "MOVED IN — the condition set in edition 2 was met twice" is a sentence that closes a loop. "MOVED IN — growing momentum" is a sentence that means nothing.

`NO CHANGE` is a real answer and should be common. A radar where most blips move every edition is not tracking reality; it is tracking whoever attended the last meeting.

**This field is checkable, and it should be checked.** It is prose an author types, nothing about a snapshot can tell you it is wrong, and it is the field a reader trusts most — the perfect conditions for a claim that quietly stops being true. Comparing two editions catches a ring that moved while the field denies it, a direction claimed backwards, and last edition's value carried forward. `techradar diff -fail-on-problems` does this in CI; doing it by eye in review does not work, because the reviewer is reading the new file and the contradiction lives in the pair.

## 7. Confidence is separate from ring

Ring answers *what should we do*. Confidence answers *how sure are we*. They come apart constantly, and collapsing them loses information.

A Hold with weak confidence — one bad experience, possibly circumstantial — is a genuinely different claim from a Hold with strong confidence, and readers deserve to know which they are looking at. Publishing both honestly is what makes people trust the radar when it is emphatic.

## 8. The weekly signal sweep

Editions are the wrong unit for gathering. Sitting down to write edition 4 from a cold start is expensive enough that it keeps getting postponed, and that is how radars die.

Instead, gather continuously and publish periodically:

1. **Weekly**, sweep the sources — new artefacts in repositories, retro notes, incident reviews, anything that touches an existing blip's exit condition. Write it to a dated file. Fifteen minutes.
2. Produce **candidate** changes, not changes: *this blip's stated condition now appears to be met, here is the evidence*.
3. **Never edit the radar during a sweep.** The sweep proposes; a review disposes. Keeping those separate is what stops the radar from drifting one small unreviewed edit at a time.
4. When enough candidates accumulate — or a scheduled date arrives — run a review, accept or reject each one, and cut an edition.

The discipline is the separation. A sweep that can silently promote a blip is not a sweep, it is an unreviewed commit.

## 9. Editions are a publishing decision

Increment the edition when you publish to an audience, or when more than a handful of blips move at once. Small in-flight corrections do not deserve a version bump.

Mark what changed. Readers who saw the last edition need to find the delta in seconds, not re-read forty blips looking for differences — which is why `editionAdded` and `editionUpdated` drive visible badges in the viewer. If the delta is not obvious at a glance, most readers will not look for it at all.

## 10. Anti-patterns

**The logo wall.** Blips with a name, a ring, and nothing else. Nobody can act on it and nobody can argue with it, which are the same problem.

**Reprinting somebody else's radar.** Public radars describe another organisation's context. A blip belongs on *your* radar when you have evidence from *your* context — otherwise it is Assess at best, and probably not a blip at all.

**Ring inflation.** Everything drifts inward over time because moving something outward requires telling a team their work is now discouraged. Watch for an edition where nothing moved outward at all; that is usually a sign of avoidance, not stability.

**Consensus laundering.** Softening a Hold until nobody objects produces a blip that says nothing. If the organisation genuinely disagrees, publish the disagreement — a recorded dissent is more useful than a smoothed-over recommendation.

**The unattributed quote.** "Some teams feel that…" is not evidence. Name the role at minimum. Anonymity is fine when it is *specified* anonymity — "Tech Lead, Fulfilment" tells a reader how much weight to give the claim; "some teams" does not.

## 11. What a good blip looks like

- **What it is** — one sentence, no jargon, understandable by someone outside the discipline.
- **Why this ring** — the actual argument, in a named person's voice. This is what people read; the rest is scaffolding.
- **Risks / exit condition** — what would move it, or what to watch for.
- **Movement** — the code plus the trigger.
- **Evidence** — at least one entry, kind-tagged, followable.

If the reasoning field could be swapped between two blips without anyone noticing, it is not reasoning. Write the sentence only this blip could have.

---

## Summary

1. Tag every piece of evidence `stated` or `observed`.
2. The innermost ring requires both.
3. Where they disagree, that gap is the finding — publish it.
4. Every ring is an instruction with a verb.
5. Hold requires a named harm.
6. Every blip names the condition that would move it.
7. Sweep weekly, propose candidates, never edit the radar without review.
8. Mark the delta so readers can find it in seconds.
