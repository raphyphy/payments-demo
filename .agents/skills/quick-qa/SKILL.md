---
name: quick-qa
description: Answer technical, architecture, or codebase questions directly and concisely without intensive lookups, deep searches, or editing files. Use when the user asks for a quick Q&A, explanation, or sanity check.
---

# Quick Q&A

Provide fast, direct answers to the user's question without unnecessary research or tool calls.

## Rules

1. **Answer first**: Give the direct answer in the first 1–2 sentences. Keep the full response short and scannable.
2. **Minimal lookups**: Do not run broad searches, directory sweeps, or read unrelated files. Only read a file if the question directly references something you cannot answer from context (at most 1–2 targeted reads).
3. **No edits or side effects**: Do not modify files, run builds/tests, or kick off subagents unless the user explicitly asks.
4. **Be honest about uncertainty**: If answering accurately would require checking a file or running a command, say so briefly and offer to look it up instead of guessing or doing an exhaustive search upfront.
5. **Stay concise**: Use short bullets or a tiny code snippet when helpful. Skip long preambles and recaps.
