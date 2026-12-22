-- Skill players, refreshed daily from Sleeper.
CREATE TABLE players (
    id   text PRIMARY KEY, -- Sleeper ID
    name text NOT NULL,
    pos  text NOT NULL,
    team text NOT NULL DEFAULT '',
    age  real NOT NULL DEFAULT 0
);

-- What the market says a player or pick is worth, one row a day.
-- source is 'experts' (DynastyProcess) or 'trades' (Dynasty Dealer).
CREATE TABLE prices (
    source     text NOT NULL,
    day        date NOT NULL,
    asset      text NOT NULL, -- Sleeper ID, or 'pick:2027 1.04'
    superflex  real,
    one_qb     real,
    PRIMARY KEY (source, day, asset)
);
CREATE INDEX prices_by_asset ON prices (asset, source, day);

CREATE TABLE leagues (
    id        text PRIMARY KEY, -- this season's Sleeper league ID
    name      text NOT NULL,
    season    int  NOT NULL,
    superflex boolean NOT NULL,
    my_roster int  NOT NULL
);

-- Who held whom. Backfilled weekly from past matchups, then daily.
CREATE TABLE rosters (
    league    text NOT NULL REFERENCES leagues (id) ON DELETE CASCADE,
    day       date NOT NULL,
    roster_id int  NOT NULL,
    team      text NOT NULL,
    players   text[] NOT NULL,
    PRIMARY KEY (league, day, roster_id)
);

-- What the outlook model said, and when. league is '' for the built-in test
-- forecasts, which come from training/train.py.
CREATE TABLE forecasts (
    league     text NOT NULL,
    made_on    date NOT NULL,
    for_season int  NOT NULL, -- the season next_year is about
    player     text NOT NULL,
    name       text NOT NULL,
    pos        text NOT NULL,
    next_year  real NOT NULL, -- chance of a starter season
    years      real,          -- expected starter seasons in three years
    star       real,
    PRIMARY KEY (league, for_season, made_on, player)
);

-- What really happened.
CREATE TABLE outcomes (
    league  text NOT NULL,
    season  int  NOT NULL,
    player  text NOT NULL,
    starter boolean NOT NULL,
    final   boolean NOT NULL, -- false while the season is still going
    PRIMARY KEY (league, season, player)
);
