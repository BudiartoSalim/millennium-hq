// The real transport: node:http and node:https. Not fetch: Node's fetch
// (undici) has its own 300 s limits on the headers and on the body, which
// only the undici package can change, and llama-server sends no headers for
// a non-streamed reply until the reply is done. A slow model's runs failed
// at 300 s whatever --timeout said. node:http has no time limit of its own,
// so the timer in send is the only one. It follows no redirect and does not
// decode bodies; each request gets its own connection, closed after it.
// TCP keepalive is on for that connection: a reply can take hours, and a
// server that dies without closing the connection is noticed by the probes
// rather than only when --timeout fires.
import { request as httpRequest, type IncomingMessage } from "node:http";
import { request as httpsRequest } from "node:https";
import { Unreachable, type Transport } from "./client.ts";

/** keepAliveDelayMs is how long a connection is idle before the first keepalive probe. */
export const keepAliveDelayMs = 30_000;

/** nodeTransport sends a request with node:http or node:https, by the URL's scheme. */
export const nodeTransport: Transport = (outgoing) =>
  new Promise((resolve, reject) => {
    const url = new URL(outgoing.url);
    const secure = url.protocol === "https:";
    const request = (secure ? httpsRequest : httpRequest)(url, { method: "POST", headers: outgoing.headers, agent: false, signal: outgoing.signal });
    // Connected means the TCP connection is up and, for https, the TLS
    // handshake is done: an error before that is a connection that could
    // not be made, one after it an exchange that broke off.
    let connected = false;
    request.on("socket", (socket) => {
      socket.setKeepAlive(true, keepAliveDelayMs);
      socket.once(secure ? "secureConnect" : "connect", () => (connected = true));
    });
    request.on("error", (error) => reject(connected ? error : new Unreachable(error.message)));
    request.on("response", (response) => {
      const refused = encodingRefused(response);
      if (refused === undefined) {
        resolve({ status: response.statusCode ?? 0, statusText: response.statusMessage ?? "", body: response });
        return;
      }
      response.destroy();
      request.destroy();
      reject(new Error(refused));
    });
    request.end(outgoing.body);
  });

// encodingRefused says why a body is refused: the request asks for an
// unencoded one, and decoding one anyway would put a decompressor on what
// the server sends. Only "identity", or no Content-Encoding, is read.
function encodingRefused(response: IncomingMessage): string | undefined {
  const coding = String(response.headers["content-encoding"] ?? "").trim().toLowerCase();
  if (coding === "" || coding === "identity") return undefined;
  return `the response is encoded (Content-Encoding ${JSON.stringify(coding.slice(0, 40))}); the harness asked for an unencoded body and does not decode one`;
}
