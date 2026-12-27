package run

import "testing"

func TestIsCoverPotentialMatch(t *testing.T) {
	tests := []struct {
		name string
		selectedTitle string
		selectedArtist string
		existingTitle string
		existingArtist string
		want bool
	}{
		{name:"same song different performer",selectedTitle:"Blue Moon",selectedArtist:"Cover Artist",existingTitle:"Blue Moon",existingArtist:"Original Artist",want:true},
		{name:"case and spacing differences",selectedTitle:"  BLUE   MOON ",selectedArtist:"Cover Artist",existingTitle:"Blue Moon",existingArtist:"Original Artist",want:true},
		{name:"same artist is not a cover",selectedTitle:"Blue Moon",selectedArtist:"Original Artist",existingTitle:"Blue Moon",existingArtist:"Original Artist",want:false},
		{name:"different title is not a cover",selectedTitle:"Blue Moon (Live)",selectedArtist:"Cover Artist",existingTitle:"Blue Moon",existingArtist:"Original Artist",want:false},
		{name:"missing artist is not a cover",selectedTitle:"Blue Moon",selectedArtist:"",existingTitle:"Blue Moon",existingArtist:"Original Artist",want:false},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T) {
			got:=isCoverPotentialMatch(test.selectedTitle,test.selectedArtist,test.existingTitle,test.existingArtist)
			if got!=test.want { t.Fatalf("isCoverPotentialMatch()=%v; want %v",got,test.want) }
		})
	}
}
