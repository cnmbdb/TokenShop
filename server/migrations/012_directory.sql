CREATE TABLE newapi_directory(
 id bigint PRIMARY KEY,username text NOT NULL,email text NOT NULL,
 status integer NOT NULL,seen boolean NOT NULL DEFAULT true,
 updated_at timestamptz NOT NULL DEFAULT now()
);
