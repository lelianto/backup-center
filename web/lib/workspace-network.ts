import {lookup} from "node:dns/promises";
import {BlockList, isIPv4} from "node:net";
import {RequestError} from "./request-error";

const nonPublic = new BlockList();
for (const [address, prefix] of [
  ["0.0.0.0", 8], ["10.0.0.0", 8], ["100.64.0.0", 10], ["127.0.0.0", 8],
  ["169.254.0.0", 16], ["172.16.0.0", 12], ["192.0.0.0", 24], ["192.0.2.0", 24],
  ["192.88.99.0", 24], ["192.168.0.0", 16], ["198.18.0.0", 15], ["198.51.100.0", 24],
  ["203.0.113.0", 24], ["224.0.0.0", 3],
] as const) nonPublic.addSubnet(address, prefix);

export async function workspacePostgresAddress(host: string) {
  const fail = () => new RequestError(400, "Use a PostgreSQL endpoint with a public IPv4 address.");
  if (!isIPv4(host) && !/^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/i.test(host)) throw fail();
  const addresses = isIPv4(host) ? [{address: host}] :
    await lookup(host, {family: 4, all: true}).catch(() => {throw fail();});
  if (!addresses.length || addresses.some(({address}) => nonPublic.check(address))) throw fail();
  // Pass both hostname and address to libpq so certificate verification uses the hostname without re-resolving it.
  return addresses[0].address;
}
