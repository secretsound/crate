/**
 * Minimal WebAuthn glue: the server speaks the JSON form of the W3C types
 * (base64url strings), the browser API wants ArrayBuffers.
 */

export function supportsPasskeys(): boolean {
  return typeof window !== 'undefined' && !!window.PublicKeyCredential && !!navigator.credentials
}

function fromB64(s: string): ArrayBuffer {
  const pad = '='.repeat((4 - (s.length % 4)) % 4)
  const bin = atob((s + pad).replace(/-/g, '+').replace(/_/g, '/'))
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out.buffer
}

function toB64(buf: ArrayBuffer | null | undefined): string | undefined {
  if (!buf) return undefined
  let s = ''
  for (const b of new Uint8Array(buf)) s += String.fromCharCode(b)
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

type Json = Record<string, any> // eslint-disable-line @typescript-eslint/no-explicit-any

interface Descriptor {
  id: string
  type: string
  transports?: string[]
}

function descriptors(list?: Descriptor[]) {
  return list?.map((d) => ({ ...d, id: fromB64(d.id) })) as PublicKeyCredentialDescriptor[] | undefined
}

export async function createPasskey(options: { publicKey: Json }): Promise<Json> {
  const pk = options.publicKey
  const cred = (await navigator.credentials.create({
    publicKey: {
      ...pk,
      challenge: fromB64(pk.challenge),
      user: { ...pk.user, id: fromB64(pk.user.id) },
      excludeCredentials: descriptors(pk.excludeCredentials),
    } as PublicKeyCredentialCreationOptions,
  })) as PublicKeyCredential | null
  if (!cred) throw new Error('cancelled')
  const r = cred.response as AuthenticatorAttestationResponse
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: (cred as { authenticatorAttachment?: string }).authenticatorAttachment,
    response: {
      attestationObject: toB64(r.attestationObject),
      clientDataJSON: toB64(r.clientDataJSON),
      transports: r.getTransports?.() ?? [],
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  }
}

export async function getPasskey(options: { publicKey: Json }): Promise<Json> {
  const pk = options.publicKey
  const cred = (await navigator.credentials.get({
    publicKey: {
      ...pk,
      challenge: fromB64(pk.challenge),
      allowCredentials: descriptors(pk.allowCredentials),
    } as PublicKeyCredentialRequestOptions,
  })) as PublicKeyCredential | null
  if (!cred) throw new Error('cancelled')
  const r = cred.response as AuthenticatorAssertionResponse
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: (cred as { authenticatorAttachment?: string }).authenticatorAttachment,
    response: {
      authenticatorData: toB64(r.authenticatorData),
      clientDataJSON: toB64(r.clientDataJSON),
      signature: toB64(r.signature),
      userHandle: toB64(r.userHandle),
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  }
}

