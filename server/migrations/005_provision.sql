ALTER TABLE supplier_resources
 ADD COLUMN provider text NOT NULL DEFAULT 'openai' CHECK(provider IN ('openai','anthropic','gemini')),
 ADD COLUMN automatic boolean NOT NULL DEFAULT false,
 ADD COLUMN stage text NOT NULL DEFAULT 'legacy',
 ADD COLUMN service_user_id bigint UNIQUE,
 ADD COLUMN key_id bigint UNIQUE,
 ADD COLUMN channel_id bigint UNIQUE;
CREATE UNIQUE INDEX isolated_resource_groups ON supplier_resources(group_id) WHERE automatic AND group_id>0;
