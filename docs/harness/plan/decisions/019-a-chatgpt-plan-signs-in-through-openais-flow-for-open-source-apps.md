# 019. A ChatGPT plan signs in through OpenAI's flow for open-source apps

Decided: 2026-12-04

---

## The problem

A person who pays for a ChatGPT plan and holds no key of a provider could not use the harness, though the plan is what many people already pay for, and [F4.1: Model and provider](../../features/F4-configuration.md#f41-model-and-provider) lets a person bring the model they pay for. OpenAI offers a sign-in for open-source apps that run on the person's own machine: the app registers itself, and the person's plan answers its requests on the public Responses API.

---

## The choice

- **OpenAI's sign-in for open-source apps.** The harness registers as Gotato, with PKCE and a callback on `127.0.0.1`, keeps the person's tokens in `~/.config/gotato/chatgpt.json` with mode `0600`, and renews the access token when a Run needs it.
- **A provider of its own.** The plan is the provider `chatgpt`, on the wire `openai-responses` at `https://api.openai.com/v1`, with the models the plan lists at sign-in and no rates, since the plan pays. Its requests take the shape the plan accepts: the tools in an `additional_tools` item, and no `max_output_tokens`, `temperature` or cache options.
- **Started through the Daemon.** A Client starts a sign-in on a route of the Daemon and shows the address to open; `gotato-run` does so when `GOTATO_SIGN_IN=chatgpt` is set. The harness opens no browser.

---

## Not chosen

- **The route of the Codex CLI.** Other agent tools reach the plan by sending the Codex CLI's client ID to `chatgpt.com/backend-api`. OpenAI's documents say not to point this flow at those endpoints, and a change on OpenAI's side would end it.
- **A key alone.** A person with a plan and no key would stay outside.

---

## Consequences

Code for one provider now sits in the harness and in the Responses wire, behind the provider `chatgpt` and the setting `ChatGPTPlan`, and every other provider is reached as before. An organization can refuse its plan to open-source apps: the first sign-in, on 2026-12-04, was refused so (`3p_delegated_access_policy_denied`), and OpenAI shows the refusal on its own page with no word back to the harness. A harness on a server is an app hosted remotely, which OpenAI admits only after its interest form. The window shows OpenAI's button and the label of plan usage once it offers the sign-in.
