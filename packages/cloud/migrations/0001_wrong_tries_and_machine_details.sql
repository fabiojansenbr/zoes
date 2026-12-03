CREATE TABLE "code_tries" (
	"key" text NOT NULL,
	"window_start" timestamp with time zone NOT NULL,
	"count" integer NOT NULL,
	CONSTRAINT "code_tries_key_window_start_pk" PRIMARY KEY("key","window_start")
);
--> statement-breakpoint
ALTER TABLE "device_codes" ADD COLUMN "used_at" timestamp with time zone;--> statement-breakpoint
ALTER TABLE "devices" ADD COLUMN "revoked_by" uuid;--> statement-breakpoint
ALTER TABLE "machines" ADD COLUMN "os" text;--> statement-breakpoint
CREATE INDEX "code_tries_window_start" ON "code_tries" USING btree ("window_start");--> statement-breakpoint
ALTER TABLE "devices" ADD CONSTRAINT "devices_revoked_by_devices_id_fk" FOREIGN KEY ("revoked_by") REFERENCES "public"."devices"("id") ON DELETE set null ON UPDATE no action;