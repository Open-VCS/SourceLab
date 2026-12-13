import { spawn, type ChildProcessWithoutNullStreams } from "node:child_process";
import { createInterface } from "node:readline";
import { assert, choice, host, test } from "@anomaly/tear/mbt";

type Action = "claim" | "finish" | "schedule" | "inspect";
type Snapshot = { leased: boolean; due: boolean };
type Round = { changed: boolean[]; snapshot: Snapshot };

const queue = host({
  async open() {
    const binary = process.env.SOURCELAB_TEAR_MIRROR_BINARY;
    if (!binary) throw new Error("Run scripts/test-tear-mirror.sh to compile the Go host first");
    const child = spawn(binary, ["-test.run", "^TestTearMirrorQueueHost$"], {
      stdio: ["pipe", "pipe", "inherit"],
      env: { ...process.env, SOURCELAB_TEAR_MIRROR_HOST: "1" },
    });
    const exited = new Promise<string | null>((resolve) => {
      child.once("error", (error) => resolve(error.message));
      child.once("close", (code, signal) => resolve(code === 0 ? null : String(code ?? signal)));
    });
    const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
    const receive = async <T>(): Promise<T> => {
      const line = await lines.next();
      if (line.done) throw new Error(`Mirror test host stopped: ${await exited}`);
      try {
        return JSON.parse(line.value) as T;
      } catch {
        throw new Error(`Mirror test host returned: ${line.value}`);
      }
    };
    try {
      return { stdin: child.stdin, exited, receive, snapshot: await receive<Snapshot>() };
    } catch (error) {
      child.kill();
      await exited;
      throw error;
    }
  },
  async act(app, action: Action) {
    return (await sendRound(app, [action]))[0];
  },
  round: sendRound,
  observe: (app): Snapshot => app.snapshot,
  async close(app) {
    app.stdin.end();
    const error = await app.exited;
    if (error) throw new Error(`Mirror test host failed: ${error}`);
  },
});

type Connection = {
  stdin: ChildProcessWithoutNullStreams["stdin"];
  exited: Promise<string | null>;
  receive<T>(): Promise<T>;
  snapshot: Snapshot;
};

async function sendRound(app: Connection, actions: Action[]): Promise<boolean[]> {
  const active = actions.filter((action) => action !== "inspect");
  app.stdin.write(`${JSON.stringify(actions)}\n`);
  const previous = app.snapshot;
  const result = await app.receive<Round>();
  app.snapshot = result.snapshot;
  const count = result.changed.filter(Boolean).length;
  assert(count <= 1, "one-successful-transition-per-round");
  assert(count === Number(active.length > 0), "requested-transition-completes");
  const action = active[0];
  const expected = action === "claim" ? { leased: true, due: true }
    : action === "finish" ? { leased: false, due: false }
    : action === "schedule" ? { leased: false, due: true }
    : previous;
  assert(result.snapshot.leased === expected.leased && result.snapshot.due === expected.due,
    "persisted-lease-and-schedule-agree");
  return result.changed;
}

export default test({
  id: "mirror-queue",
  maxSteps: 10,
  concurrency: 2,
  hosts: { queue },
  choices(w) {
    const { leased, due } = w.snapshots.queue;
    const change: Action = leased ? "finish" : due ? "claim" : "schedule";
    return [choice<Action>(change, 4), choice<Action>("inspect")];
  },
  act(w, action: Action) {
    w.hosts.queue.send(action);
  },
});
