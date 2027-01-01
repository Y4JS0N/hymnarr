# Edge cases

Odd situations Hymnarr has met and now handles. Nearly all have an automatic test. Found a new one? [Open an issue](https://github.com/Y4JS0N/hymnarr/issues).

## The same song, written differently

- Short forms: "I'm" and "I Am", "Can't" and "Cannot", "Gimme" and "Give Me", "Thinkin" and "Thinking"
- Abbreviations: "Mr." and "Mister", "St." and "Saint", "Pt. II" and "Part 2", "Vol." and "Volume", "Ver." and "Version"
- British and American spelling, accents, umlauts ("Für" and "Fuer"), "&" and "and", "Sh*t"
- Words that say nothing about the song: "Official Video", "HD", "4K", "feat.", "prod. by", "Bonus Track"
- Other alphabets, and titles made only of signs
- Uploads called "Artist - Title", also when the title starts like a version ("Piano Man", "Live Forever")
- Uploads by a label whose title names an artist with a very short name, such as "ABC - Song"
- Uploads called "Artist | Title", and "Artist - Title ft. Guest" where the guest is a known artist
- Channel names with "- Topic", "VEVO" or "Official" added, and an artist who is really called Topic

## Different songs that look alike

- "Falling" and "Calling", "Part 1" and "Part 2", "Can" and "Can't"
- Live, remix, acoustic, karaoke, instrumental, slowed, sped up and demo versions, and songs recorded again
- An upload called "Artist - Live" or "Artist - 2015 Remaster" on a playlist, and a song in the library called just that
- Songs whose whole name is a version word, such as "Stripped", "Studio" or "Piano Piano"
- "Type A Ver." is a version, "Ven a ver." is not
- The same words in Spanish, Portuguese, French, Italian and German
- A film and a version in one note: `From "Film"/Instrumental`
- The same title with other guests ("feat. Becky G" and "feat. Ayra Starr"), or from another film
- One film written in two ways ("Dune: Part Two" and "Dune (Part 2)"), its sequels, and a film made again ("Godzilla" of 1998 and 2014)
- Guests credited under another name ("Kanye West" and "Ye"): you are asked about the upload
- Recordings for a show or a radio session, "Recorded in Paris", "Alternate Take", "Drumless", "(Inst.)" and "Accapella", also when they are as long as the song
- Remixes by different people, and "Super Slowed" and "Ultra Slowed"
- Tribute and cover acts, also when only the title names them
- Karaoke albums that say so only in the name of the album
- Clean and explicit editions in the list of doubles

## Songs you have under another name

- Known by their place on the album, also with two discs, a translated title or another edition
- Known through MusicBrainz, also after another program moved or replaced the file
- Known by the Spotify link that spotDL left in the file
- One recording with two Spotify ids, also when its file moves or its download is deleted
- One recording code that belongs to two different songs
- Such a song on two playlists counts as there on both

## Songs you removed

- They stay away until you ask for them, also when the same recording comes back under another id or in another alphabet
- A song you brought back is not fetched if you drop its last link before it arrives
- Many songs removed at once do not block the page
- "Try again" on a removed song does not cause a full sync at every start

## Plugin and helper

- The plugin and a helper never work at the same time, also when one of them ends in the middle of a move or a helper is started later
- After a move, removed songs stay away and finished downloads in the inbox are filed, not loaded again
- Another music folder than the helper's is refused
- With a proxy entered, the plugin downloads nothing rather than go out without it
- A file that an older version took for the wrong song: you are asked, and only once

## Your files and the disk

- The disk is missing, empty or lost during a scan: Hymnarr stops and does not download everything again
- Locked folders, `lost+found`, `#recycle` and `@eaDir` do not stop a sync
- Artist folders that are locked, or only links, do not hold up other artists
- No file is replaced; a new one gets a number
- No half songs in the library, and downloads survive a crash
- A file that vanishes just while it gets a new name is kept
- An existing folder `singles` is used, and no second one called `Singles` is made
- A download with the same name as a file you already had is not mistaken for it
- Disks without hard links or without permissions
- Damaged files, files that ffprobe warns about, odd file names and very long titles
- Only playlist files Hymnarr wrote itself are written over, unless you ask for more with `-take-over`
- The file of a playlist you stop syncing follows songs that were moved or replaced, and never lands in the file of another playlist with the same name

## Links and sites

- A playlist that was read only in part never counts as the whole one
- A site that refuses does not stop the others, nor use up their share of the songs per sync
- Songs that are blocked in your country, paid or protected do not end a sync
- An artist or album link that fails is tried again after a day, and at once after a sync by hand, a new proxy or a restart
- An error goes away once the link can be read again
- One link in two spellings counts once
- A playlist someone named "Album - Mix" is no album
- Spotify sign-ins that end early, and artists with very many songs
- An outage at Spotify is not blamed on your key
- Songs from album links are compared by their recording code too
- Very long lyrics

## Helper and page

- The settings are gone: Hymnarr stops and does not go online without your proxy
- A proxy changed in the middle of a sync counts at once
- The password of the proxy is not shown in messages
- Two helpers cannot use the same data
- A restart does not start a sync, and programs that hang are ended
- Buttons pressed during a sync count
- The clock is set back
- A song that left one playlist and is on another shows one state, not two
- A song that left its only playlist before it was found is no longer listed as missing
- The page keeps trying while HolyArrs does not answer, and goes on after a form is sent with Enter

## Not solved

- Is the music folder on a network share? After a restart of the server HolyArrs can take it for another folder and turn the plugin off. Choose the folder again on the Plugins page; nothing is lost.
- Bandcamp turns away most downloads at the moment ([README](README.md#good-to-know)).
- The steps for Unraid have not been tried on a real one yet ([#12](https://github.com/Y4JS0N/hymnarr/issues/12)).
