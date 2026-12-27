-- Deep/entity links for in-app notifications so the staff web app and the
-- future client mobile app can route a click to the right screen.
ALTER TABLE in_app_notifications ADD COLUMN web_link    TEXT;
ALTER TABLE in_app_notifications ADD COLUMN mobile_link TEXT;
