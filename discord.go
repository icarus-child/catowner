package main

import (
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cartridge-gg/discordgo"
)

type Guild struct {
	id          string
	songQueue   []*Song
	isPlaying   bool
	skipChannel chan bool
}

func getGuildFromID(guildID string) (guild *Guild) {
	for _, guild := range guilds {
		if guild.id == guildID {
			return guild
		}
	}
	panic(errors.New("processing bot is being run in an unregistered guild, did you add the bot correctly?"))
}

func getUserVoiceChannel(guild *discordgo.Guild, event *discordgo.InteractionCreate) (error, string) {
	for _, vs := range guild.VoiceStates {
		if vs.UserID == event.Member.User.ID {
			return nil, vs.ChannelID
		}
	}
	return errors.New("could not find User.ID in VoiceStates slice"), ""
}

func startPlaying(session *discordgo.Session, voiceChannelID string, guild *Guild) (err error, discordError string) {
	vc, err := session.ChannelVoiceJoin(guild.id, voiceChannelID, false, true)
	if err != nil {
		guild.songQueue = make([]*Song, 0)
		return err, "Error while joining voice call, clearing queue"
	}

	deadline := time.Now().Add(10 * time.Second)

	for {
		vc.RLock()
		ready := vc.Ready && vc.OpusSend != nil
		vc.RUnlock()

		if ready {
			break
		}

		if time.Now().After(deadline) {
			vc.Disconnect()
			return fmt.Errorf("voice connection timed out"), "Voice connection not ready"
		}

		time.Sleep(50 * time.Millisecond)
	}

	log.Println("Voice connection ready")

	for {
		if len(guild.songQueue) == 0 {
			log.Println("Queue empty; exiting playback loop")
			break
		}

		song := guild.songQueue[0]
		log.Printf("Playing song: %s", song.Metadata.Title)

		err, discordError = playSong(vc, song, guild.skipChannel)
		guild.songQueue = guild.songQueue[1:]
		if err != nil {
			break
		}

		time.Sleep(250 * time.Millisecond)
	}
	vc.Disconnect()
	if err != nil {
		guild.songQueue = make([]*Song, 0)
		return err, discordError + ", clearing queue"
	}

	return nil, ""
}

func playSong(vc *discordgo.VoiceConnection, song *Song, skip chan bool) (error, string) {
	start := time.Now()

	err, dcaSong := song.getDCA()
	if err != nil {
		return err, "Internal Error: Failed to encode mp3 to dca"
	}

	log.Printf("DCA produced %d packets in %v", len(dcaSong), time.Since(start))

	if err := vc.Speaking(true); err != nil {
		log.Printf("Speaking(true) failed: %v", err)
		return err, "Failed to start speaking"
	}
	defer vc.Speaking(false)

	sent := 0
	for i, buff := range dcaSong {
		select {
		case skipped, ok := <-skip:
			log.Printf("Skip signal: value=%v, open=%v, packet=%d/%d",
				skipped, ok, i, len(dcaSong))

			if !ok {
				skip = nil
			} else if skipped {
				return nil, ""
			}
		default:
		}

		vc.OpusSend <- buff
		sent++
	}

	log.Printf("Sent %d packets in %v", sent, time.Since(start))
	return nil, ""
}
