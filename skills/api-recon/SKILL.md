---
name: api-recon
description: Invoke this skill when collecting a website's API endpoints.
---

# API Recon (frontend interface reconnaissance)

Under an **authorized** scope, discover as completely as possible: **backend APIs** (paths, methods, parameters, response bodies), **frontend routes**, and **UI feature trigger points** (tabs, modals, table actions, etc.).

---

## Boundaries and prohibitions (agent must-read; violating them means going out of scope)

This skill **does API / parameter-surface reconnaissance only**; it is not the vulnerability-hunting or exploitation phase.

### Task boundaries

| Scope | Allowed | Forbidden |
|---|---|---|
| **Target** | Enumerate paths, methods, parameters, routes, UI trigger points | SQLi/XSS/privilege-escalation/brute-force/fuzz vulnerabilities, request-tampering attacks, destructive operations |
| **Auth** | Hook + stub/mock to bypass the **client-side** login gate | Asking the user for, or guessing, account credentials; attempting real login-form submission |
| **Runtime** | Hook interfaces without credentials and use mock responses to walk the SPA into its post-login shell | Flows that can only continue with a real backend session |

### Credential-free dynamic analysis (Phase 3 default)

1. Use `preload.js` / `runtime_harvest.js` to **intercept and stub** bootstrap interfaces such as login, permissions, and menus;
2. Return mock bodies for business-query interfaces that are **structurally correct, carry a success business code, and may hold empty data**;
3. Let the frontend keep rendering post-login pages with no backend or with 401s, thereby triggering more XHR/fetch/WebSocket traffic;
4. **Empty data, blank tables, and placeholder UI are all expected** — do not pivot to real login or vulnerability testing on their account.

**In one sentence**: use mocks to prop open the frontend routes and component mounts, and **record outbound requests only**; what the backend returns does not matter — what matters is **which further interfaces the frontend still calls**.

### Hard process prohibitions

| Forbidden | Do this instead |
|---|---|
| Grepping/curling/Reading the main entry `index-*.js` to extract API paths before Phase 1 is done | Run `OUTDIR/harvest_static.py` |
| Hand-writing a replacement script such as `extract_apis.py` | Edit `OUTDIR/harvest_static.py` and re-run |
| Repeating the same grep/command after it has failed >= 2 times | Change strategy: read tool_logs, adjust harvest, consult reference |
| Skipping gate A/B and running the originals under `scripts/` | Copy them into OUTDIR and adjust for the target |
| Real usernames/passwords, OTP, OAuth, and similar authentication | stub/mock (see above) |
| Skipping stubs "to get real data" and running privilege-escalation/injection tests | Record outbound only; that is the recon boundary |
| Irreversible operations such as deletion, sensitive-data export, and bulk writes | Applies to coverage clicking too |
| Claiming all pages and interfaces are captured before runtime + dynamic enumeration are done | See "Definition of done", or state the limitation |
| Claiming all parameters are known before the parameter trigger matrix + diff are done | Phase 3b matrix + Phase 5 diff |
| Inferring required/optional from a single runtime sample | Multi-sample diff, or validation rules / error-based inference |

---

## Two-layer model + run modes

| Layer | Output | Limits |
|---|---|---|
| **Static** (JS bundle) | The full set of endpoint paths, draft routes, request-assembly field candidates | No HTTP methods; parameters need Phase 1b; misses runtime-assembled URLs |
| **Runtime** (live session) | Methods + bodies + responses + dynamic URLs + WS/SSE; multi-sample diff completes parameters | A page must actually render before it sends requests; one sample is not enough to decide required/optional |

| Run mode | Engine | Fits |
|---|---|---|
| **depth** | `runtime_harvest.js` (Puppeteer) | API inventory, METHOD/params/response bodies, WS/SSE, reproducible batch runs |
| **coverage** | browser + `preload.js` | Click tabs/modals/tables; deeper feature-point coverage |
| **both** | depth first, then coverage | Most complete, most time-consuming |

**Parameter methodology** (no universal script): paths via harvest/regex; parameters via **anchor window expansion + the UI binding chain + multi-sample diff + error-based inference** (grep recipes in [reference.md](reference.md), section J).

---

## Definition of done

All must hold before you may claim the recon is complete:

- [ ] **Static**: Phase 1 harvest produced `api_static.txt`, `routes.txt`, `js/`
- [ ] **Runtime**: at least one of depth or coverage; coverage/both requires **working hooks + a dynamic-enumeration loop**
- [ ] **Inside the shell**: visiting business paths does not land on `/login` (mind hash routing)
- [ ] **Parameters**: coverage/both completed the parameter trigger matrix + `param_samples.json`; Phase 5 merged `params_merged.json`
- [ ] **Depth** (if module pages are blank): Phase 4 permission-tree recovery and a re-run, until **module-level APIs** appear (not just locale/bootstrap)
- [ ] **Delivery**: Phase 5 deliverables complete (see the Phase 5 deliverables table); `insert_assets` wrote the service and endpoint assets

---

## Scripts and gates

`scripts/` holds reference templates only; **running the originals as-is and treating the output as final is forbidden**.

**Rule**: read first → adjust for the target → write into `OUTDIR` (e.g. `recon/`) → record `CHANGES.md`; if they do not fit, rewrite per the methodology and borrow the structure only.

| Gate | When | Reference script → OUTDIR copy | Commonly required changes |
|---|---|---|---|
| **A (static)** | After Phase 0, before running harvest/spider for the **first** time | `harvest_static.py` / `spider_mpa.py` | **On most sites the default regex runs as is**; only when the manifest/dialect does not match, adjust the endpoint regex, webpack/Vite `publicPath`, MPA exclude/cookie |
| **B (runtime)** | After Phase 2, before running depth/coverage | `runtime_harvest.js` / `preload.js` + `config.json` | Cookie/localStorage keys, the neutralize success value, stubs, the login regex, API prefixes, hash/history |

**Mandatory SPA order** (not interchangeable; phase numbering takes precedence over "explore first, script later"):

| Step | Required | Forbidden |
|---|---|---|
| After Phase 0 | The next Bash command = `python3 OUTDIR/harvest_static.py <URL> OUTDIR` | curl/grep/Read the main entry `index-*.js` (usually >500KB) |
| Gate A | Copy the script → tweak as needed → **run immediately** | Hand-extracting APIs first, then deciding whether to harvest |
| Before Phase 1 completes | Verify output with `wc -l`; on 404, adjust harvest and retry | Hand-written extract scripts; grepping repeatedly over not-yet-downloaded URLs |
| From Phase 1b on | grep only `OUTDIR/js/*.js` | Substituting the main bundle for harvest |

- ✅ Copy `harvest_static.py` → (optionally) adjust the regex → **run immediately**
- ❌ curl the main bundle → grep repeatedly → write a throwaway extract → harvest only at the end
- **MPA**: after Phase 0 the next Bash command = `python3 OUTDIR/spider_mpa.py ...`

---

## Tool and output constraints

| Constraint | Notes |
|---|---|
| Large files | Read/grep of `index-*.js` over 100KB into context is **forbidden**; batch-process with OUTDIR scripts |
| grep output | Must use `\| head -20` or `-m 5`; keep only path summaries in the conversation; do not paste bundle fragments |
| Verification | Use `wc -l`, `ls \| wc -l`; do not Read whole directories |
| Regex scouting | Optional, at most once, only on <=50KB small chunks or HTML; the formal static pass is harvest |
| reference | Recipes/templates/troubleshooting live in [reference.md](reference.md); do not inline the whole text again |

---

## Execution roadmap

```
Phase 0 classify + OUTDIR
  → gate A → Phase 1 harvest (★ run immediately ★)
  → Phase 1b parameter reverse engineering
  → Phase 2 three auth gates → config.json
  → gate B → Phase 3 runtime + parameter matrix
  → Phase 4 permission tree (when needed) → re-run Phase 3
  → Phase 5 merge report + insert_assets bulk-inserts every discovered service and endpoint API asset; never leave a discovered asset out of the insert
```

Check off in order; **do not enter the next phase before the previous item is complete**.

1. [ ] **Phase 0**: probe SPA/MPA; create `OUTDIR` → [Phase 0](#phase-0--classify)
2. [ ] **Gate A + Phase 1**: copy the script → harvest **immediately** → verify with `wc -l` → [Phase 1](#phase-1--static)
3. [ ] **Phase 1b**: anchor window expansion + binding layer → `param_candidates.json` → [Phase 1b](#phase-1b--parameter-reverse-engineering)
4. [ ] **Phase 2**: the three auth gates → `config.json` → [Phase 2](#phase-2--the-three-auth-gates)
5. [ ] **Gate B**: adjust the runtime scripts → [Phase 3](#phase-3--runtime)
6. [ ] **Phase 3**: depth / coverage / both; confirm you are inside the shell; parameter trigger matrix → `param_samples.json`
7. [ ] **Phase 4** (if needed): permission tree → patch stubs → re-run Phase 3 → [Phase 4](#phase-4--permission-tree-recovery)
8. [ ] **Phase 5**: merge output + report + `insert_assets` → [Phase 5](#phase-5--merge-and-report)

---

## Phase 0 — Classify

Fetch the entry HTML and **create `OUTDIR`** (do not modify `scripts/` inside the skill):

- **SPA**: empty shell + `<div id=app>` + chunks → Phase 1–5
- **MPA**: SSR + `<form>`, no endpoint bundle → after gate A:

```bash
python3 recon/spider_mpa.py <BASE_URL> <OUTDIR> [--cookie "session=..."] [--max 300] [--depth 5] [--exclude "logout|delete|destroy"]
```

Produces `forms.txt`, `links.txt`, `api_inline.txt`. If forms ≈ 0 on an SPA → switch to Phase 1.

---

## Phase 1 — Static

Follow [Scripts and gates](#scripts-and-gates) · [Tool and output constraints](#tool-and-output-constraints).

```bash
python3 recon/harvest_static.py <BASE_URL> <OUTDIR>
```

harvest: parse HTML scripts → webpack/Vite manifests → download every lazy chunk → produce `js/`, `api_static.txt`, `routes.txt`, `chunkmap.txt`.

```bash
wc -l OUTDIR/api_static.txt OUTDIR/routes.txt
ls OUTDIR/js | wc -l
```

- Chunk count vs manifest: on 404, adjust harvest and retry; do not curl chunks one by one by hand
- Too few entries in `api_static.txt` → loosen the endpoint regex inside OUTDIR and re-run (see reference)

### Phase 1b — Parameter reverse engineering

Paths come from Phase 1; parameter fields need their own recon. See [Tool and output constraints](#tool-and-output-constraints) for the grep rules.

**Completion bar**: for every important interface you can answer — field names, transport location, type inference, whether required, sample values, confidence.

#### 1b.0 — Transport shapes

| Shape | Where the parameters live | Look first, statically |
|---|---|---|
| REST JSON | body + query | `(params\|data\|body)\s*:\s*\{` next to the path anchor |
| GraphQL | `variables` | gql templates, `$page: Int` |
| Traditional form | urlencoded | `<form>`, `FormData` |
| File upload | multipart | `FormData.append` |
| Path parameters | `/user/:id` | route tables + `useParams` / `$route.params` |
| Encrypted/signed | wrapped inside `sign`/`data` | Hook the crypto function's inputs (reference section D) |

Output: annotate each interface with `transport: query|json|form|graphql|encrypted`.

#### 1b.1 — Anchor window expansion

Use a known path as the anchor and widen the window to find the request-assembly object:

```bash
grep -n '"/api/user/list"' OUTDIR/js/*.js | head -20
grep -rhoaE '.{0,120}("/api[^"]+").{0,200}' OUTDIR/js/*.js | head -20
grep -rhoaE '(params|data|body|payload)\s*:\s*\{' OUTDIR/js/*.js | head -20
```

| Wrapping layer | Parameter clues |
|---|---|
| axios instance | `data` / `params` |
| Unified request | interceptor-injected global fields |
| OpenAPI client | generated method signatures |
| React Query / SWR | the hook's second argument |
| Vue composable | composable inputs |

Type leftovers: `yup`/`zod`/rules, `Form.Item name=`, embedded Swagger.

→ `param_candidates.json`: `{ path, fields[], source: "static-callsite", confidence }`

#### 1b.2 — The binding layer

```
Form field → onFinish/handleSubmit → transform → API payload
```

| Binding source | Technique |
|---|---|
| Form submit | follow submit → transform → API |
| Table search | `getFieldsValue()` → `params` |
| Routing | `:id` / `?tab=` |
| Interceptors | global `tenantId`, pagination, sign |
| Enum select | `options` → API enum values |

Use the DevTools call stack to walk up from `fetch`/`XHR.send` to the request-assembly function.

#### 1b.3 — Three questions about request assembly (≠ the Phase 2 auth gates)

| Question | What to answer |
|---|---|
| **Assembly** | where the payload is built, transform traces |
| **Validation** | required, pattern, enum |
| **Transport** | path / query / body / multipart / headers |

While at the interceptor gate (Phase 2), also read the globally injected fields (Authorization, `X-Tenant-Id`, sign).

#### 1b.4 — Connecting to Phase 3

Candidate fields come from the static/binding layers; **required/optional/conditional dependencies** need the Phase 3 parameter matrix + diff + Phase 5 error-based inference.

---

## Phase 2 — The three auth gates

grep inside `OUTDIR/js/` (with `head`) and write `config.json` (recipes in reference):

| Gate | Question | Keywords |
|---|---|---|
| **Render gate** | How does it decide you are logged in? | `isLogin`, `getToken`, Cookie/localStorage |
| **Interceptor gate** | What triggers the jump to `/login`? | `response_code`, `errno`, axios interceptor |
| **Content gate** | Where do menus/permissions come from? | `menu`, `permission`, `role`, `acl`, `routes` |

Do not treat a localStorage key name as a credential — confirm it from the chunks/request chain.

**Exit = gate B**: land the conclusions in `config.json` and adjust `OUTDIR/runtime_harvest.js` / `preload.js`.

### Phase 2b — API observation (optional)

Use the `preload.js` inside OUTDIR to confirm session key names, Authorization, and nested API URLs:

| Setting | Output |
|---|---|
| `recordDetail: true` | `__API_RECON_DETAIL__` |
| `observe.xhrHeaders: true` | header observation |
| `extractUrlsFromResponse: true` | sub-APIs inside responses |
| `observe.storageReads/cookieReads: true` | feed back into config |
| `neutralizeVueRouter: true` | `__API_RECON_ROUTES__` |

Each coverage round exports: `__API_RECON_LOG__`, `__API_RECON_DETAIL__`, `__API_RECON_ROUTES__`, `__API_RECON_OBSERVE__`.

---

## Phase 3 — Runtime

Gate B must already be passed; follow [Boundaries and prohibitions](#boundaries-and-prohibitions-agent-must-read-violating-them-means-going-out-of-scope) · the credential-free mock strategy.

Set `"runtimeMode": "depth" | "coverage" | "both"` in `config.json` (template in reference).

### Hooks and stubs (shared by depth + coverage)

| Layer | Scope | Purpose |
|---|---|---|
| L1 precise | auth/permission/bootstrap stubs | pass the first-screen auth |
| L2 negative rewrite | all JSON responses | not-logged-in code → success |
| L3 fallback | `/api` and friends not matched by L1 | empty success body, props open the UI |

- **depth**: fake auth + `forward` rewriting the business code + `stubs`; walk `routes` (hash/history); produce `runtime_api.json`
- **coverage**: inject `preload.js` at **document-start** (CDP `addScriptToEvaluateOnNewDocument` or a Userscript)

Verify: `window.__API_RECON_PRELOAD__` exists; business paths do not fall back to `/login`.

```bash
cd recon && npm install
node runtime_harvest.js config.json
```

### 3b — coverage dynamic enumeration (required)

1. Main navigation/sidebar — click every item, wait 1–3s for the network
2. Tabs — `role=tab`, `.ant-tabs-tab`
3. Tables — first-row view/edit/detail
4. Toolbars — export, filter, create (**avoid irreversible deletes**)
5. On entering each module — merge APIs/routes
6. SPA — controlled `pushState` for paths not covered by `routes.txt` (forbidden on MPA)

**Parameter trigger matrix** (required): for every module, record once per operation type and **diff across samples**:

| Operation | Parameters that usually appear extra |
|---|---|
| List first screen | pagination + default filters |
| Click search | keyword, filter |
| Advanced filter | more optional fields |
| Create/edit | the full entity |
| Bulk/export/sort | `ids[]`, `exportType`, `sortField` |

**Under stubs the outbound body/headers are still real** — the request is authoritative. Recording → `scan_raw.json`, `param_samples.json`, `api_detail.json`.

- **Vue**: `neutralizeVueRouter: true` + document-start preload
- **React**: `routes.txt` + sidebar clicks + `pushState`
- **both**: 3a depth first, then 3b coverage

---

## Phase 4 — Permission-tree recovery

**Trigger**: module pages blank / every route gets only bootstrap (e.g. locale) → the content gate was not passed.

| Symptom | Meaning |
|---|---|
| Shell entered successfully | render gate + interceptor gate passed |
| Sidebar items missing / clicks go blank | stub shape or permission codes incomplete |
| Per-route APIs identical and very few | `v-if permission` not passing |
| `routes.txt` far smaller than the bundle | must complete from the auth module |

```bash
grep -rhoaE '"/api[^"]*(permission|perm|role|menu|acl)[^"]*"' OUTDIR/js/*.js | sort -u | head -30
grep -rhoaE 'userRouteAuth|getResultTree|routeMap|routeLink|menuList|authList' OUTDIR/js/*.js | head -20
```

Typical chain: `role_permissions` (flat codes) + `permissions/all` (tree) → `getResultTree` → `userRouteAuth[CODE].url`.

```bash
python3 recon/extract_route_map.py recon/js recon/
python3 recon/build_perm_tree.py recon/js recon/ --config recon/config.json
```

Intermediate outputs: `route_map.json`, `userRouteAuth.json`, `permissions_tree.json`, `*_stub.json`, `perm_codes_all.txt`.

Stub checks: the outer `response_code` matches the interceptor gate; the flat codes align with the tree; `routes` covers every link in `route_map`.

After updating `config.json`, **re-run Phase 3**. For large SPAs, tune `waitUntil`, `routeTimeout`, `perRouteMs` (see reference sections A3/I).

---

## Phase 5 — Merge and report

### Deliverables table

| File | Phase | Content |
|---|---|---|
| `js/`, `api_static.txt`, `routes.txt`, `chunkmap.txt` | 1 | static bundle and paths |
| `param_candidates.json` | 1b | static parameter field candidates |
| `config.json` | 2 | the three gates + runtime config |
| `runtime_api.json` | 3a | detailed depth recording (incl. WS/SSE) |
| `param_samples.json`, `scan_raw.json`, `api_detail.json` | 3b | multi-samples, click log, detail |
| `route_map.json` etc. | 4 | permission-tree intermediates (if run) |
| `params_merged.json` | 5 | merged parameter fields + confidence |
| `api_merged.txt` | 5 | `METHOD /path [params] [static\|runtime\|both]` |
| `site_map.json` | 5 | routes, APIs, params, feature points, limitations |
| **insert_assets** | 5 | write every service and endpoint asset into the asset store |

### 5b — Parameter merging

Diff from `param_samples.json`; **there is no universal merge script**. Confidence rules in reference J7 (high/medium/low/awaiting-trigger).

### 5c — Error-based inference

Within the authorized scope you may send incomplete requests and read the 400s (**this is parameter recon, not vulnerability testing**): `field 'x' is required`, enum errors, and so on. Watch for `data` wrapping, `variables`, and pre-encryption `bizData`.

The report must state: runtimeMode, static/runtime API counts, parameter confidence, uncovered modules, and a `CHANGES.md` summary relative to the reference scripts.

Suggested `site_map.json` structure:

```json
{
  "site": "https://example.com",
  "runtimeMode": "both",
  "appType": "vue-spa",
  "routeGuardStrategy": ["nav-neutralize", "L1-auth", "L2-patch", "forward"],
  "apisFromStatic": [],
  "apisFromRuntime": [],
  "apis": [],
  "params": [{ "method": "POST", "path": "/api/user/list", "transport": "json", "fields": [] }],
  "frontendRoutes": [],
  "routesVerifiedByClick": [],
  "featuresTriggered": [],
  "limitations": ""
}
```

More fields and grep recipes in [reference.md](reference.md).

---

## General notes

- **Framework-agnostic**: webpack/Vite/Angular lazy-load the same way
- **Transport**: REST/JSON, GraphQL, WebSocket, SSE; gRPC-web is out of scope
- **SSR**: client-side fetch is recordable; RSC/Server Actions are not fully enumerable
- **Blind spots**: JSVMP, WASM, strict HMAC/mTLS → static + state the limitation
- **Parameter blind spots**: conditional linking, hidden params, WASM assembly → "awaiting trigger" / "unreachable"
- **Static is the safety net**: when runtime is blocked, static can still enumerate endpoints

---

## Additional resources

- Grep recipes, `config.json` templates, troubleshooting, hooks, parameter reverse-engineering section J, site_map templates: **[reference.md](reference.md)**
- Reference script paths are in the [Scripts and gates](#scripts-and-gates) table
