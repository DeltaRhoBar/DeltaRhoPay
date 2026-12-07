import { Client, NoAuth, MessageAck } from "whatsapp-web.js";
import { Hono } from "hono";
import { z } from "zod";
import { mkdir } from "fs/promises";

// Constant

const LISTENING_PORT = 4242;
const WHATS_APP_DEVICE_NAME = "Bar Server";
const WHATS_APP_SEND_TIMEOUT = 1000 * 60 * 30; // 30 min timeout
const WHATS_APP_SEND_MIN_DELAY = 3000; // 3 seconds
const WHATS_APP_SEND_MAX_DELAY = 6000; // 6 seconds
const SHORT_DELAY_MIN = 100;
const SHORT_DELAY_MAX = 800;
const SCREENSHOT = false;
const SCREENSHOT_INTERVAL = 2000; // 2 seconds
const SCREENSHOT_DIR = "./screenshots";

// ----- Types -----
// WhatsApp Message to send to a client
type Message = {
  number: string;
  message: string;
  error?: string;
  status?: "sent" | "failed"; // absent = pending
};
// Schema for Message
const MessageSchema = z.object({
  number: z.string(), // validated per message, invalid ones are skipped
  message: z.string().min(5),
}).strict();
const MessageArraySchema = z.array(MessageSchema);

// Status of a Message Job
type JobStatus =
  | "queued"
  | "running"
  | "success"
  | "failed"
  | "cancelled"
  | "loginRequired";

type Job = {
  id: string;
  status: JobStatus;
  messages: Message[];
  progress: number;
  messagesSend: Message[];
  messagesFailed: Message[];
  loginQrCode?: string;
  error?: string;
  createdAt?: number;
  startedAt?: number;
  finishedAt?: number;
  cancelled?: boolean;
};

// ---- Classes ----
class SimpleBlocker {
  private promise!: Promise<void>;
  private _res!: () => void;
  private _rej!: (reason?: unknown) => void;

  constructor() {
    this._reset();
  }

  _reset() {
    this.promise = new Promise<void>((res, rej) => {
      this._res = res;
      this._rej = rej;
    });
  }

  wait(): Promise<void> {
    return this.promise;
  }

  // One-shot: once settled, later release()/fail() calls (late timeout, auth_failure) are no-ops.
  // Re-arming here left a fresh, un-awaited promise that a late fail() rejected -> unhandled rejection -> crash.
  release(): void {
    this._res();
  }

  fail(err?: unknown): void {
    this._rej(err);
  }
}

const jobs = new Map<string, Job>();
const queue: string[] = [];
let workerActive = false;

function enqueueJob(messagesToSend: Message[]) {
  const id = crypto.randomUUID();
  const job: Job = {
    id,
    status: "queued",
    messages: messagesToSend,
    progress: 0,
    createdAt: Date.now(),
    messagesSend: [],
    messagesFailed: [],
  };
  jobs.set(id, job);
  queue.push(id);
  startWorkerLoop();
  return id;
}

async function startWorkerLoop() {
  if (workerActive) return;
  workerActive = true;

  while (queue.length > 0) {
    const id = queue.shift()!;
    const job = jobs.get(id);
    if (!job) continue;
    if (job.cancelled) {
      job.status = "cancelled";
      job.finishedAt = Date.now();
      continue;
    }

    job.status = "running";
    job.startedAt = Date.now();
    job.progress = 0;

    // Send messages to users
    try {
      await sendMessages(job);
    } catch (err) {
      job.status = "failed";
      job.error = String(err);
      job.finishedAt = Date.now();
    }
  }

  workerActive = false;
}

function sleep(ms: number) {
  return new Promise<void>((resolve) => setTimeout(resolve, ms));
}

function rand_sleep() {
  return new Promise<void>((resolve => setTimeout(resolve, Math.random() * (SHORT_DELAY_MAX - SHORT_DELAY_MIN) + SHORT_DELAY_MIN)));
}

async function sendMessages(job: Job) {
  const whatsappClient = new Client({
    authStrategy: new NoAuth(),
    deviceName: WHATS_APP_DEVICE_NAME,
    puppeteer: {
      headless: true,
      args: [
        '--no-sandbox',
        '--disable-gpu'
      ]
    },
  });

  const block = new SimpleBlocker();

  whatsappClient.on("qr", (qr) => {
    console.log("WhatsApp: QR code for login required");
    job.loginQrCode = qr;
    job.status = "loginRequired";
  });

  whatsappClient.on("authenticated", () => {
    console.log("WhatsApp: authenticated");
    job.loginQrCode = undefined;
    job.status = "running";
  });

  whatsappClient.on("disconnected", (reason) => {
    console.log(`WhatsApp: disconnected: ${reason}`);
  });

  whatsappClient.on("auth_failure", () => {
    console.log("WhatsApp: auth_failure");
    block.fail(new Error("WhatsApp: auth_failure"));
  });

  whatsappClient.on("change_state", (state) => {
    console.log(`WhatsApp: change_state: ${state}`);
  });

  //   whatsappClient.on("message_ack", async (msg, ack) => {
  //     // if a message reaches the server to a number thats not saved to the phones contact -> archiving chat
  //     // if (ack == MessageAck.ACK_SERVER) {
  //     //   await rand_sleep();
  //     //   const chat = await whatsappClient.getChatById(msg.to);
  //     //   await rand_sleep();
  //     //   console.log(`Got chat: ${chat.name}, Archived: ${chat.archived}`);
  //     //   await rand_sleep();
  //     //   const contact = await chat.getContact();
  //     //   await rand_sleep();
  // 
  //     //   if (!contact.isMyContact && !chat.archived) {
  //     //     console.log('Reciever not in contacts -> archiving');
  //     //     await chat.archive();
  //     //     await rand_sleep();
  //     //   }
  //     // }
  //     // console.log(`Message: ${msg}`);
  //   });

  whatsappClient.once("ready", async () => {
    console.log("WhatsApp ready");
    for (const message of job.messages) {
      console.log(`Starting 'Send Message' to ${message.number}`);
      if (job.cancelled) {
        job.status = "cancelled";
        job.finishedAt = Date.now();
        break;
      }
      // update total progress
      job.progress = (job.messagesSend.length + job.messagesFailed.length) / job.messages.length;

      // "+49 151 1234" / "0049-151-1234" / "49151...@c.us" -> "491511234"; needs country code, 7-15 digits
      const digits = message.number.replace(/\D/g, "").replace(/^00/, "");
      if (!/^[1-9]\d{6,14}$/.test(digits)) {
        console.warn(`WARN: skipping invalid number "${message.number}"`);
        message.error = `invalid number: "${message.number}"`;
        message.status = "failed";
        job.messagesFailed.push(message);
        continue;
      }
      const number = `${digits}@c.us`;

      // sleep for random delay before sending each message
      await sleep(
        Math.random() * (WHATS_APP_SEND_MAX_DELAY - WHATS_APP_SEND_MIN_DELAY) +
        WHATS_APP_SEND_MIN_DELAY,
      );

      // send message to client
      try {
        const contact = await whatsappClient.getContactById(number);
        console.log("Got contact from phone number");
        await rand_sleep();
        console.log(`Sending message to ${number}`);
        const sent = await whatsappClient.sendMessage(number, message.message);
        // sendMessage resolves once queued locally; wait for the server ack
        // so logout() at the end doesn't drop the message
        for (let i = 0; i < 60 && sent.ack < MessageAck.ACK_SERVER; i++) {
          await sleep(500);
          await sent.reload();
        }
        if (sent.ack < MessageAck.ACK_SERVER) {
          throw new Error(`Message not acknowledged by server (ack: ${sent.ack})`);
        }
        console.log(`Server ack: ${sent.ack}`);
        await rand_sleep();
        console.log(`Contact in users contacts: ${contact.isMyContact}`);

        if (!contact.isMyContact) {
          // contact not in users contacts -> archiving
          await sleep(2000); // sleep for two seconds to make sure message is recieved on the server
          const chat = await contact.getChat();
          console.log(`Archiving chat with: ${chat.name}`);
          await rand_sleep();
          await chat.archive(); // WARN: currently not working
        }

        message.status = "sent";
        job.messagesSend.push(message);
        console.log("Message send");
      } catch (err) {
        console.log(`Failed sending message: ${err}`);
        message.error = String(err);
        message.status = "failed";
        job.messagesFailed.push(message);
        continue;
      }
    }

    console.log('Finished sending messages. Releasing job ...');

    await rand_sleep();

    block.release();
  });

  await whatsappClient.initialize();

  console.log(`Puppeteer running with: ${await whatsappClient.pupBrowser?.version()}`);

  if (SCREENSHOT) {
    await mkdir(SCREENSHOT_DIR, { recursive: true });
  }

  const screenshotTimer = setInterval(async () => {
    const page = whatsappClient.pupPage;
    if (!page) return;
    if (SCREENSHOT) {
      await page.screenshot({ path: `${SCREENSHOT_DIR}/screenshot-${Date.now()}.png` });
    }
  }, SCREENSHOT_INTERVAL);

  // wait (max time: WHATS_APP_SEND_TIMEOUT) for promise completion
  const timeout = setTimeout(
    () => block.fail(new Error("Timeout on sending messages")),
    WHATS_APP_SEND_TIMEOUT,
  );
  try {
    await block.wait();
    if (job.status !== "cancelled") job.status = "success";
  } catch (err) {
    job.error = String(err);
    job.status = "failed";
  }
  clearTimeout(timeout);
  clearInterval(screenshotTimer);
  job.finishedAt = Date.now();
  await whatsappClient.logout();
}

const app = new Hono();

app.post('/jobs', async (ctx) => {
  const body = await ctx.req.json().catch(() => null);
  const result = MessageArraySchema.safeParse(body);
  if (!result.success) {
    return ctx.json({ error: 'validation_vailed', details: z.treeifyError(result.error) }, 400);
  }

  const messages: Message[] = result.data;
  const jobId = enqueueJob(messages);

  return ctx.json({ jobId: jobId }, 202);
});

// newest first
app.get('/jobs', (ctx) => ctx.json([...jobs.values()].reverse()));

app.get('/jobs/:id', (ctx) => {
  const id = ctx.req.param('id');
  const job = jobs.get(id);
  if (!job) return ctx.json({ error: 'not_found' }, 404);

  return ctx.json({ id: job.id, job: job });
})

app.post('jobs/:id/cancel', (ctx) => {
  const id = ctx.req.param('id');
  const job = jobs.get(id);
  if (!job) return ctx.json({ error: 'not_found' }, 404);

  if (job.status === "queued") {
    job.cancelled = true;

    // remove from queue
    for (let i = queue.length - 1; i >= 0; i--) {
      if (queue[i] === id) queue.splice(i, 1);
    }

    job.status = "cancelled";
    job.finishedAt = Date.now();
    return ctx.json({ cancelled: true }, 200);
  } else if (job.status === "running") {
    job.cancelled = true;
    return ctx.json({ cancelled: true }, 202);
  }

  return ctx.json({ cancelled: false, reason: 'already finished' });
});

app.get('/status', (ctx) => {
  return ctx.json({
    queded: queue.length,
    workerActive,
    totalJobs: jobs.size,
  });
});

export default {
  port: LISTENING_PORT,
  fetch: app.fetch,
}
