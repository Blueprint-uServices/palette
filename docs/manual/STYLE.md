# User Manual Style Guide

This guide keeps the User Manual consistent, together with the root `README.md` and the examples' `README.md` files that it links to. Read it before you write or change one of these pages. The documentation follows the style and layout of [Blueprint's](https://github.com/Blueprint-uServices/blueprint) documentation.

## Audience

The reader wants to model their own microservice system with Palette. They know microservices, tracing and Docker. They may be provided intuition of statistics or causal modelling where necessary, but they are not expected to be experts in these fields. They are not expected to know Palette's codebase or its implementation details.

## Layout

- The root `README.md` says what Palette is and links to everything else.
- `docs/manual/` holds the User Manual. Its `README.md` is a numbered table of contents, and each page covers one step of using Palette.
- Each example in `examples/` has a `README.md` that says what the example is and how to compile and run it.
- Getting Started does not repeat commands. It points to the quickstart and to the Apollo example, which hold them.

## Voice

- Write plain, simple English. Keep sentences and pages short.
- Use "you" for instructions ("you run the `process` spec") and "we" in walkthroughs ("we will compile and run Apollo").
- Use the present tense and the active voice ("Palette fits a model", not "a model is fitted").
- Use colons sparingly. Prefer two sentences.

## Explaining

- Explain an idea only as far as the reader needs it to choose a knob's value. If an idea does not change what the reader does, leave it out.
- Explain on the page of the knob it decides, not on a separate concepts page.
- Explain in everyday words. No formulas, and no detail of how the code does it.
- Bold a term where it is first defined, and define it in one sentence ("A **composite** is …"). After that, write it plainly. Every bolded term goes in the glossary.

## Words

- Give each concept one name, the one the code uses, and use it everywhere.
- Put code names in backticks, spelled exactly as in the code. This covers flags, files, specs, functions and JSON keys.
- Leave out project history. No branch names, commit hashes, finding numbers or "used to".

## Pages that describe a step

Pages for a step of the pipeline (such as `process`, `downscale`, `composite`, `recalibrate`) share one shape:

1. What the step does, in a few sentences.
2. The command.
3. Its knobs, as a table with columns flag, default and what it decides. Below the table, a short note for each knob the reader may want to change, saying when to change it.
4. The files it writes.

Quickstart pages link to the previous and next quickstart pages in a Following the Quickstart section, then end with a Further Reading section that links to the advanced pages, one line per link, each saying what the reader gains.

## Commands

- Say what a command does, then show it.
- One command per fenced `bash` block, copy-pasteable, with real flag names.
- Write values the reader fills in as `<placeholder>`.
- Show output only where the reader needs it to check their run.

## Links

- Link to code with relative links, as Blueprint does ("see the [Apollo wiring](../../examples/apollo/wiring)").
- Link instead of repeating. A knob is described on one page only.

## Emojis

Use emojis rarely, and only in body text or list items, such as the links in the root `README.md`. Never in headings.

## Figures

Label lines exactly Actual, Palette and Palette Downscaled. Use linear axes, with limits picked from the data.

## Format

- Markdown only.
- Headings in title case.
- One line per paragraph, not wrapped.
