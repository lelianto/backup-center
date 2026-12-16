// Injected only into the test server. SendMQ traffic stays on loopback.
const realFetch = globalThis.fetch;
globalThis.fetch = (input, init) => {
  const prefix = "https://sendmq.com/";
  if (typeof input === "string" && input.startsWith(prefix)) {
    input = process.env.TEST_SENDMQ_ORIGIN + "/" + input.slice(prefix.length);
  }
  return realFetch(input, init);
};
