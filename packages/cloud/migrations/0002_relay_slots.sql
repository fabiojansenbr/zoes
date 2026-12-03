ALTER TABLE "machines" ADD COLUMN "route" text;--> statement-breakpoint
ALTER TABLE "machines" ADD COLUMN "relay_slot" smallint;--> statement-breakpoint
CREATE UNIQUE INDEX "machines_user_relay_slot" ON "machines" USING btree ("user_id","relay_slot");--> statement-breakpoint
ALTER TABLE "machines" ADD CONSTRAINT "machines_route" CHECK ("machines"."route" IN ('network', 'relay'));--> statement-breakpoint
ALTER TABLE "machines" ADD CONSTRAINT "machines_relay_slot" CHECK ("machines"."relay_slot" IN (1, 2));--> statement-breakpoint
ALTER TABLE "machines" ADD CONSTRAINT "machines_relay_slot_matches_route" CHECK (("machines"."route" IS NOT DISTINCT FROM 'relay') = ("machines"."relay_slot" IS NOT NULL));