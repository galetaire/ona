export interface TxtAnswer {
  /** The TXT values at the owner name, each record's strings joined. */
  values: string[];
  /** The resolver validated the answer with DNSSEC (the AD flag). */
  authenticated: boolean;
  /** NOERROR, NXDOMAIN, SERVFAIL… */
  rcode?: string;
}

/** Looks up TXT at an owner name. A bare array counts as not validated. */
export type LookupTxt = (owner: string) => Promise<TxtAnswer | string[]>;

export interface ResolveOptions {
  /** "host", "host:port" (plain DNS, e.g. Dit on port 5300) or an https:// DoH URL. */
  resolver?: string;
  /** Your own lookup instead of a resolver. */
  lookupTxt?: LookupTxt;
}

export interface Resolved {
  ok: true;
  /** "hola@galetaire", or just "galetaire" for _@galetaire. */
  address: string;
  /** The record's owner name, e.g. "hola._nostr.galetaire", or the name itself ("galetaire") when the key came from its own TXT record, which can be on the Handshake chain. */
  owner: string;
  local: string;
  name: string;
  /** 64 lower-case hex characters. */
  pubkey: string;
  /** Where to deliver private messages (NIP-17). May be empty. */
  inbox: string[];
  /** Where the key publishes. May be empty. */
  relays: string[];
  /** The https:// address of the owner's picture, if the record gives a valid one. */
  pic?: string;
  dnssec: true;
}

export type FailureCode =
  | 'invalid-address'
  | 'not-validated'
  | 'no-record'
  | 'ambiguous'
  | 'resolver-error'
  | 'unreachable';

export interface NotResolved {
  ok: false;
  code: FailureCode;
  /** A sentence for people. */
  reason: string;
  address?: string;
  owner?: string;
}

export function resolve(address: string, options: ResolveOptions): Promise<Resolved | NotResolved>;

export function createResolver(options: ResolveOptions): {
  resolve(address: string): Promise<Resolved | NotResolved>;
};

export function parseAddress(input: string): {local: string; name: string; address: string; owner: string};

/** name: which address a record at the name itself is for (name=), "_" when absent. */
export function parseRecord(value: string): {pubkey: string; relays: string[]; inbox: string[]; name: string; pic?: string} | null;

export function resolverLookup(server: string): (owner: string) => Promise<TxtAnswer>;

export class ResolveError extends Error {}
