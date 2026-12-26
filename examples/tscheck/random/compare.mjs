// Sends random values to the server of ../random and compares its answer with
// the Zod schemas and with openapi.json (checked by ajv). See run.sh.
import { readFileSync } from "node:fs";
import AjvModule from "ajv-draft-04"; // the JSON Schema OpenAPI 3.0 is built on
import formatsModule from "ajv-formats";

const [dir, seed, perType] = [process.argv[2], Number(process.argv[3]), Number(process.argv[4])];
const base = "http://127.0.0.1:38124";
const S = await import(`${dir}/schemas.ts`);
const { createClient } = await import(`${dir}/client.ts`);
const doc = JSON.parse(readFileSync(`${dir}/openapi.json`, "utf8"));
const routes = JSON.parse(readFileSync(`${dir}/routes.json`, "utf8"));
const api = createClient({ baseUrl: base });

let state = seed >>> 0;
const rnd = () => ((state = (Math.imul(state, 1664525) + 1013904223) >>> 0) / 2 ** 32);
const pick = (list) => list[Math.floor(rnd() * list.length)];

const ajv = new (AjvModule.default ?? AjvModule)({ strict: false });
(formatsModule.default ?? formatsModule)(ajv);
for (const f of ["byte", "binary"]) ajv.addFormat(f, true);
// A schema that ajv refuses to load fails the run by itself.
const compile = (schema) => ajv.compile({ ...structuredClone(schema), components: doc.components });

// "null" is not among them: for a json:",string" number the server reads it as
// null, which only the Zod schema says.
const texts = ["", "a", "ab", "abc", "bb", "ccc", "abcdef", "a@b.co", "http://x.io/a", "6ba7b810-9dad-11d1-80b4-00c04fd430c8", "2026-12-26", "2026-02-30", "2026-12-26T10:00:00Z", "AQI=", "AQIDBA==", "AQ", "1", "-1", "1.5", "true", "red", "green", "10.0.0.1", "😀😀", "😀😀😀😀😀"];
const numbers = [0, -1, 1, 2, 3, 7, 50, 99, 100, 127, 128, 300, 65535, 65536, 1.5, -0.5];
const anything = [...texts, ...numbers, null, true, false, [], {}, [1], ["a"], { a: 1 }, { 1: 1 }];

/** A value for an OpenAPI schema, wrong in about one of eight places. */
function value(schema, depth = 0) {
  if (schema?.$ref) schema = doc.components.schemas[schema.$ref.split("/").pop()];
  if (!schema || rnd() < 0.12) return pick(anything);
  if (schema.anyOf) return rnd() < 0.2 ? null : value(schema.anyOf[0], depth);
  if (schema.allOf) return value(schema.allOf[0], depth);
  if (schema.nullable && rnd() < 0.1) return null;
  if (schema.enum) return pick(schema.enum);
  switch (schema.type) {
    case "string":
      if (schema.format === "date-time") return pick(["2026-12-26T10:00:00Z", "2024-02-29T23:59:59.123456789+07:00"]);
      if (schema.format === "email") return "a@b.co";
      if (schema.format === "uri") return "http://x.io/a";
      if (schema.format === "uuid") return "6ba7b810-9dad-11d1-80b4-00c04fd430c8";
      if (schema.format === "date") return "2026-12-26";
      if (schema.format === "byte") return pick(["AQ==", "AQI=", "AQID", "AQIDBA=="]);
      return pick(texts);
    case "integer":
    case "number":
      return pick(numbers);
    case "boolean":
      return rnd() < 0.5;
    case "array": {
      // Inside a list the types leave out null, and more elements than a Go
      // array has, though the server takes both.
      const n = Math.floor(rnd() * (schema.minItems === 2 ? 3 : 4));
      return depth > 4 ? [] : Array.from({ length: n }, () => value(schema.items, depth + 1) ?? 1);
    }
    case "object": {
      const out = {};
      if (schema.additionalProperties) {
        for (let i = Math.floor(rnd() * 3); i > 0; i--) out[pick(["1", "2", "3", "a", "red", "green", "-1"])] = value(schema.additionalProperties, depth + 1) ?? 1;
        return out;
      }
      for (const [name, s] of Object.entries(schema.properties ?? {})) {
        if (rnd() < (schema.required?.includes(name) ? 0.93 : 0.6)) out[name] = depth > 5 ? null : value(s, depth + 1);
      }
      return out;
    }
  }
  return pick([1, "x", { a: 1 }, [1]]);
}

const post = async (path, body) => {
  const res = await fetch(base + path, { method: "POST", headers: body === undefined ? {} : { "Content-Type": "application/json" }, body: body === undefined ? null : JSON.stringify(body) });
  return { status: res.status, text: (await res.text()).trim() };
};

/** Every value that is body with one thing left out. */
function* smaller(body) {
  if (Array.isArray(body)) {
    for (let i = 0; i < body.length; i++) {
      yield body.toSpliced(i, 1);
      for (const s of smaller(body[i])) yield body.with(i, s);
    }
  } else if (body && typeof body === "object") {
    for (const key of Object.keys(body)) {
      const { [key]: inner, ...rest } = body;
      yield rest;
      for (const s of smaller(inner)) yield { ...body, [key]: s };
    }
  }
}

/** The smallest body that still shows the difference. */
async function shrink(body, shows) {
  for (let again = true; again; ) {
    again = false;
    for (const s of smaller(body)) {
      if (await shows(s)) {
        body = s;
        again = true;
        break;
      }
    }
  }
  return body;
}

let compared = 0;
const found = [];
const report = (kind, name, detail) => found.push(`${name}: ${kind}: ${detail}`);

for (const [name, info] of Object.entries(routes)) {
  const op = doc.paths[`/${name}`].post;
  if (info.fields) {
    const part = ["Form", "Query", "Headers"].find((p) => S[`${name}${p}Schema`]);
    const zod = S[`${name}${part}Schema`];
    const ask = (v) => api[name]({ [part.toLowerCase()]: v }).then(() => true, (e) => (e.status === 422 || e.status === 400 ? false : Promise.reject(e)));
    // A header can only carry characters up to U+00FF; fetch throws on others.
    const sendable = part === "Headers" ? texts.filter((t) => !/[^\x00-\xff]/.test(t)) : texts;
    const choices = { text: sendable, number: numbers, bool: [true, false], time: ["2026-12-26T10:00:00Z", ""], texts: [["a"], ["a", "b", "c"], [""], []], numbers: [[1], [1, 2, 3], []] };
    for (let i = 0; i < perType; i++) {
      const v = {};
      for (const [key, kind] of Object.entries(info.fields)) if (rnd() < 0.85) v[key] = pick(choices[kind]);
      compared++;
      const server = await ask(v);
      if (zod.safeParse(v).success !== server) {
        const min = await shrink(v, async (s) => (await ask(s)) === server && zod.safeParse(s).success !== server);
        report(server ? "the Zod schema refuses what the server accepts" : "the Zod schema accepts what the server refuses", name, JSON.stringify(min));
        break;
      }
    }
    continue;
  }

  const okOut = compile(op.responses[200].content["application/json"].schema);
  const zodOut = S[`${name}OutSchema`] ?? S[`${name}Schema`];
  const checkAnswer = (text) => {
    const v = JSON.parse(text);
    const z = zodOut.safeParse(v);
    if (!z.success) report("the Zod schema refuses the answer", name, `${text} ${JSON.stringify(z.error.issues[0])}`);
    if (!okOut(v)) report("openapi.json refuses the answer", name, `${text} ${JSON.stringify(okOut.errors[0])}`);
  };
  checkAnswer((await post(`/${name}/zero`)).text);
  const okList = compile(doc.paths[`/${name}/list`].post.responses[200].content["application/json"].schema);
  const list = await post(`/${name}/list`);
  if (!okList(JSON.parse(list.text))) report("openapi.json refuses the list", name, list.text);

  const schema = op.requestBody?.content["application/json"].schema;
  if (!schema) continue;
  const okIn = compile(schema);
  const says = { "the Zod schema": (v) => S[`${name}BodySchema`].safeParse(v).success, "openapi.json": (v) => okIn(v) };
  const reported = new Set();
  for (let i = 0; i < perType; i++) {
    const body = value(schema);
    if (!body || typeof body !== "object" || Array.isArray(body)) continue;
    compared++;
    const { status, text } = await post(`/${name}`, body);
    if (status !== 200 && status !== 400 && status !== 422) {
      report(`status ${status}`, name, JSON.stringify(body));
      break;
    }
    if (status === 200) checkAnswer(text);
    for (const [who, accepts] of Object.entries(says)) {
      // What the types leave out on purpose; see route in main.go.
      const known = (v, s, a) =>
        a ? (info.text && s === 400) || (info.document && who === "openapi.json") : info.number || info.lists || (info.bytes && /\[[\d.,-]*\]/.test(JSON.stringify(v)));
      const differs = async (v) => {
        const s = (await post(`/${name}`, v)).status;
        const a = accepts(v);
        return a !== (s === 200) && !known(v, s, a) && (s === 200) === (status === 200);
      };
      if (!reported.has(who) && accepts(body) !== (status === 200) && !known(body, status, accepts(body))) {
        reported.add(who);
        const min = await shrink(body, differs);
        report(status === 200 ? `${who} refuses what the server accepts` : `${who} accepts what the server refuses`, name, `${JSON.stringify(min)} ${(await post(`/${name}`, min)).text.slice(0, 300)}`);
      }
    }
  }
}

console.log(`seed ${seed}: ${Object.keys(routes).length} types, ${compared} values compared, ${found.length} differences`);
for (const f of found.slice(0, 40)) console.log("  " + f);
if (found.length > 0 || compared === 0) process.exit(1);
