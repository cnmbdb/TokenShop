CREATE TABLE newapi_navigation (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 enabled boolean NOT NULL DEFAULT false,
 items jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(items)='array'),
 revision bigint NOT NULL DEFAULT 0,
 updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO newapi_navigation DEFAULT VALUES;
CREATE TABLE newapi_navigation_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 source text NOT NULL CHECK (source IN ('tokenshop','newapi')),
 actor_id bigint NOT NULL CHECK (actor_id > 0),
 revision bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
UPDATE roles SET permissions=array_append(permissions,'extensions.manage') WHERE id=2 AND NOT ('extensions.manage'=ANY(permissions));
