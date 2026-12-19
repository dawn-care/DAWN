-- Paired tablets authenticate with a secret device token instead of a bare carepartner ID (#318).
-- Only the SHA-256 hash of the token (token_hash, 64 hex characters) is stored, so a leaked
-- database or backup holds no usable device credentials.
-- A token starts pending (activated_at IS NULL) when the tablet requests a pairing code, and is
-- activated (activated_at set) when a caregiver verifies that code. Pending tokens can only poll
-- pairing status or request a fresh code for the same unpaired carepartner.
-- Deleting a carepartner removes its tokens through ON DELETE CASCADE.
-- +goose Up

CREATE TABLE "DeviceToken" (
  "id" integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  "carepartner_id" integer NOT NULL REFERENCES "Carepartner" ("id") ON DELETE CASCADE,
  "token_hash" text NOT NULL UNIQUE,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "activated_at" timestamptz,
  "last_seen_at" timestamptz,
  "revoked_at" timestamptz
);

-- Revoking or activating tokens for one carepartner
CREATE INDEX "DeviceToken_carepartner_id_idx" ON "DeviceToken" ("carepartner_id");

-- At most one active (activated and unrevoked) device token per carepartner
CREATE UNIQUE INDEX "DeviceToken_one_active_per_carepartner_idx"
  ON "DeviceToken" ("carepartner_id")
  WHERE "activated_at" IS NOT NULL AND "revoked_at" IS NULL;

-- Link each pairing code to the specific pending device token issued with it so
-- verifying a code activates only that tablet's token.
ALTER TABLE "DevicePairing"
  ADD COLUMN "device_token_id" integer REFERENCES "DeviceToken" ("id") ON DELETE SET NULL;

-- +goose Down

ALTER TABLE "DevicePairing" DROP COLUMN "device_token_id";
DROP TABLE "DeviceToken";
