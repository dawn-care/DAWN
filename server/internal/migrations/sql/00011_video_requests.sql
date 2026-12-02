-- Staff can ask a carepartner's caregiver for a video when the carepartner needs one the
-- library doesn't have. The caregiver sees open requests as a notification in the caregiver
-- app and marks each done once handled.
-- Topics are the media situations staff browse by, plus asking_for_someone and
-- something_else; they are validated in Go (Topics in models/video_requests), so the list
-- can change without a schema change. asking_for_someone may name a family member; if that
-- member is deleted the request stays, without the name. message is what staff typed, if
-- anything. Every ask is its own request, since each can say something different.
-- +goose Up

CREATE TABLE "VideoRequest" (
  "id" integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  "carepartner_id" integer NOT NULL REFERENCES "Carepartner"("id") ON DELETE CASCADE,
  "topic" text NOT NULL,
  "family_member_id" integer REFERENCES "FamilyMember"("id") ON DELETE SET NULL,
  "message" text,
  "created_at" timestamptz NOT NULL DEFAULT NOW(),
  "done_at" timestamptz
);

CREATE INDEX "VideoRequest_carepartner_idx" ON "VideoRequest" ("carepartner_id");

-- +goose Down

DROP TABLE "VideoRequest";
