package folderrepair

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"explo/src/web/backend/tenant"
)

var ErrStalePlan = errors.New("folder repair plan is stale; scan the library again")

var serviceLocks sync.Map

func (s Service) lock() func() {
	value,_:=serviceLocks.LoadOrStore(filepath.Clean(s.MusicRoot),&sync.Mutex{})
	mutex:=value.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

type TrackLocation struct {
	RelativePath string
	ArtistTitle  string
	AlbumTitle   string
	VerifiedSingle bool
}

type StaleAlbumOwner struct {
	AlbumID int64
	RelativePath string
	PathHash string
	LiveTrackCount int64
}

type Service struct {
	MusicRoot string
	DataRoot  string
	Tracks    []TrackLocation
	StaleAlbumOwners []StaleAlbumOwner
	ExcludedPaths []string
}

type Operation struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	CatalogueAlbumID int64 `json:"catalogue_album_id,omitempty"`
	CataloguePathHash string `json:"catalogue_path_hash,omitempty"`
	Source      string `json:"source,omitempty"`
	Destination string `json:"destination"`
	DestinationSHA string `json:"destination_sha,omitempty"`
	BackupPath string `json:"backup_path,omitempty"`
	ArtworkName string `json:"artwork_name,omitempty"`
	Reason      string `json:"reason"`
	SourceSHA   string `json:"source_sha,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

type PathConflict struct {
	Source string `json:"source"`
	Destination string `json:"destination"`
	Reason string `json:"reason"`
}

type ArtworkConflict struct {
	Artist       string `json:"artist"`
	CuratedPath  string `json:"curated_path"`
	OtherPath    string `json:"non_curated_path"`
	CuratedSHA   string `json:"curated_sha256"`
	OtherSHA     string `json:"non_curated_sha256"`
	CuratedWidth int    `json:"curated_width,omitempty"`
	CuratedHeight int   `json:"curated_height,omitempty"`
	OtherWidth   int    `json:"non_curated_width,omitempty"`
	OtherHeight  int    `json:"non_curated_height,omitempty"`
}

type Plan struct {
	ID               string            `json:"id"`
	CreatedAt        string            `json:"created_at"`
	Operations       []Operation       `json:"operations"`
	ArtworkConflicts []ArtworkConflict `json:"artwork_conflicts"`
	PathConflicts []PathConflict `json:"path_conflicts"`
}

type ApplyResult struct {
	Applied []string `json:"applied"`
	Operations []Operation `json:"operations,omitempty"`
	Failed  string   `json:"failed,omitempty"`
}

func folderComponentMatches(left, right string) bool {
	normalize := func(value string) string {
		return norm.NFC.String(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
	}
	return strings.EqualFold(normalize(left), normalize(right))
}

func (s Service) resolveNoSymlink(root,relative string)(string,error){
	target,err:=tenant.ResolveWithinRoot(root,relative)
	if err!=nil{return "",err}
	clean:=filepath.Clean(filepath.FromSlash(relative))
	current:=root
	for _,part:=range strings.Split(clean,string(filepath.Separator)){
		if part==""||part=="."{continue}
		current=filepath.Join(current,part)
		info,statErr:=os.Lstat(current)
		if os.IsNotExist(statErr){break}
		if statErr!=nil{return "",statErr}
		if info.Mode()&os.ModeSymlink!=0{return "",errors.New("folder repair paths must not traverse symlinks")}
	}
	return target,nil
}

func (s Service) uniqueSingleDestination(base string, planned map[string][]string) (string, bool, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for suffix := 1; suffix <= 10000; suffix++ {
		candidate := base
		if suffix > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, suffix, ext)
		}
		key := strings.ToLower(filepath.Clean(candidate))
		if len(planned[key]) > 0 {
			continue
		}
		target, err := s.resolveNoSymlink(s.MusicRoot, candidate)
		if err != nil {
			return "", false, err
		}
		_, err = os.Lstat(target)
		if err == nil {
			continue
		}
		if !os.IsNotExist(err) {
			return "", false, err
		}
		return candidate, suffix > 1, nil
	}
	return "", false, errors.New("could not find a collision-free filename for verified single")
}

func (s Service) isExcluded(relative string) bool {
	clean:=filepath.ToSlash(filepath.Clean(filepath.FromSlash(relative)))
	for _,configured:=range s.ExcludedPaths {
		excluded:=filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(configured))))
		if excluded==""||excluded=="."||strings.HasPrefix(excluded,"../")||filepath.IsAbs(excluded){continue}
		if clean==excluded||strings.HasPrefix(clean,excluded+"/"){return true}
	}
	return false
}

func (s Service) validateRoots() error {
	for _, root := range []string{s.MusicRoot, s.DataRoot} {
		if !filepath.IsAbs(root) { return errors.New("folder repair roots must be absolute") }
		absolute, err := filepath.Abs(root)
		if err != nil { return err }
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil || resolved != absolute { return errors.New("folder repair roots must be canonical and must not be symlinks") }
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() { return errors.New("folder repair root is not a directory") }
	}
	return nil
}

func (s Service) planDir() (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	dir, err := s.resolveNoSymlink(s.DataRoot, filepath.Join("folder-repairs", "plans"))
	if err != nil { return "", err }
	if err := os.MkdirAll(dir, 0700); err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil { return "", err }
	absolute, err := filepath.Abs(dir)
	if err != nil || resolved != absolute { return "", errors.New("folder repair plan storage must not contain symlinks") }
	if err := os.Chmod(dir, 0700); err != nil { return "", err }
	return dir, nil
}

type applyJournal struct {
	PlanID string `json:"plan_id"`
	Started []Operation `json:"started"`
	CreatedAt string `json:"created_at"`
}

func (s Service) journalDir() (string,error) {
	if err:=s.validateRoots();err!=nil{return "",err}
	dir,err:=s.resolveNoSymlink(s.DataRoot,filepath.Join("folder-repairs","journals"))
	if err!=nil{return "",err}
	if err:=os.MkdirAll(dir,0700);err!=nil{return "",err}
	resolved,err:=filepath.EvalSymlinks(dir);if err!=nil{return "",err}
	absolute,err:=filepath.Abs(dir);if err!=nil||resolved!=absolute{return "",errors.New("folder repair journal storage must not contain symlinks")}
	if err:=os.Chmod(dir,0700);err!=nil{return "",err}
	return dir,nil
}

func syncDirectory(path string)error{
	dir,err:=os.Open(path);if err!=nil{return err}
	defer func(){_=dir.Close()}()
	return dir.Sync()
}

func (s Service) writeJournal(path string,journal applyJournal)error {
	data,err:=json.Marshal(journal);if err!=nil{return err}
	tmp,err:=os.CreateTemp(filepath.Dir(path),".journal-*");if err!=nil{return err}
	tmpPath:=tmp.Name();defer func(){_=os.Remove(tmpPath)}()
	if err:=tmp.Chmod(0600);err!=nil{_=tmp.Close();return err}
	if _,err:=tmp.Write(data);err!=nil{_=tmp.Close();return err}
	if err:=tmp.Sync();err!=nil{_=tmp.Close();return err}
	if err:=tmp.Close();err!=nil{return err}
	if err:=os.Rename(tmpPath,path);err!=nil{return err}
	return syncDirectory(filepath.Dir(path))
}

func (s Service) recoverJournals(ctx context.Context)error {
	dir,err:=s.journalDir();if err!=nil{return err}
	entries,err:=os.ReadDir(dir);if err!=nil{return err}
	for _,entry:=range entries {
		if entry.IsDir()||!strings.HasSuffix(entry.Name(),".json"){continue}
		if err:=ctx.Err();err!=nil{return err}
		path:=filepath.Join(dir,entry.Name())
		info,statErr:=os.Lstat(path)
		if statErr!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0{return errors.New("folder repair recovery journal is unsafe")}
		data,readErr:=os.ReadFile(path);if readErr!=nil{return readErr}
		var journal applyJournal
		if err:=json.Unmarshal(data,&journal);err!=nil{return fmt.Errorf("folder repair recovery journal %s is corrupt: %w",entry.Name(),err)}
		if err:=s.rollbackOperations(journal.Started);err!=nil{return fmt.Errorf("folder repair recovery for plan %s needs attention: %w",journal.PlanID,err)}
		if err:=os.Remove(path);err!=nil{return err}
		if err:=syncDirectory(dir);err!=nil{return err}
	}
	return nil
}

func (s Service) rollbackOperations(operations []Operation)error {
	var failures []error
	for i:=len(operations)-1;i>=0;i-- {
		op:=operations[i]
		destination,err:=s.resolveNoSymlink(s.MusicRoot,op.Destination)
		if err!=nil{failures=append(failures,err);continue}
		switch op.Kind {
		case "replace_artist_artwork":
			backup,backupErr:=s.resolveNoSymlink(s.DataRoot,op.BackupPath)
			if backupErr!=nil{failures=append(failures,backupErr);continue}
			if _,statErr:=os.Lstat(backup);os.IsNotExist(statErr){continue}else if statErr!=nil{failures=append(failures,statErr);continue}
			backupHash,hashErr:=hashFile(backup)
			if hashErr!=nil||backupHash!=op.DestinationSHA{failures=append(failures,ErrStalePlan);continue}
			currentHash,currentErr:=hashFile(destination)
			if currentErr!=nil{failures=append(failures,currentErr);continue}
			if err:=replaceNoFollow(backup,destination,op.DestinationSHA,currentHash);err!=nil{failures=append(failures,err)}
		case "clear_stale_album_entry":
			// Catalogue-only operation: no media file or directory is removed.
			// The handler owns the transactional tombstone update.
			continue
		case "move_misplaced_track":
			source,sourceErr:=s.resolveNoSymlink(s.MusicRoot,op.Source)
			if sourceErr!=nil{failures=append(failures,sourceErr);continue}
			_,sourceErr=os.Lstat(source)
			_,destErr:=os.Lstat(destination)
			if sourceErr==nil&&os.IsNotExist(destErr){continue}
			if os.IsNotExist(sourceErr)&&os.IsNotExist(destErr){continue}
			if sourceErr==nil&&destErr==nil{failures=append(failures,errors.New("both original and repaired track paths exist; manual recovery is required"));continue}
			if !os.IsNotExist(sourceErr)||destErr!=nil{failures=append(failures,ErrStalePlan);continue}
			hash,hashErr:=hashFile(destination)
			if hashErr!=nil||hash!=op.SourceSHA{failures=append(failures,ErrStalePlan);continue}
			if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{failures=append(failures,err);continue}
			if err:=os.Rename(destination,source);err!=nil{failures=append(failures,err)}
		case "copy_artist_artwork":
			if _,statErr:=os.Lstat(destination);os.IsNotExist(statErr){continue}else if statErr!=nil{failures=append(failures,statErr);continue}
			hash,hashErr:=hashFile(destination)
			if hashErr!=nil||hash!=op.SourceSHA{failures=append(failures,errors.New("artist artwork destination changed during recovery"));continue}
			if err:=os.Remove(destination);err!=nil{failures=append(failures,err)}
		case "create_artist_mirror":
			if _,statErr:=os.Lstat(destination);os.IsNotExist(statErr){continue}else if statErr!=nil{failures=append(failures,statErr);continue}
			if op.ArtworkName!=""&&op.SourceSHA!=""{
				artwork:=filepath.Join(destination,op.ArtworkName)
				if _,statErr:=os.Lstat(artwork);statErr==nil{
					hash,hashErr:=hashFile(artwork)
					if hashErr!=nil||hash!=op.SourceSHA{failures=append(failures,errors.New("artist mirror artwork changed during recovery"));continue}
					if err:=os.Remove(artwork);err!=nil{failures=append(failures,err);continue}
				}
			}
			if err:=os.Remove(destination);err!=nil&&!os.IsNotExist(err){failures=append(failures,errors.New("artist mirror is no longer empty; manual recovery is required"))}
		case "remove_empty_folder":
			if _,statErr:=os.Lstat(destination);os.IsNotExist(statErr){
				if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{failures=append(failures,err);continue}
				if err:=os.Mkdir(destination,0755);err!=nil&&!os.IsExist(err){failures=append(failures,err)}
			}else if statErr!=nil{failures=append(failures,statErr)}
		default:
			failures=append(failures,fmt.Errorf("unknown recovery operation %q",op.Kind))
		}
	}
	return errors.Join(failures...)
}

func (s Service) Scan(ctx context.Context) (Plan, error) {
	unlock:=s.lock()
	defer unlock()
	if err := s.validateRoots(); err != nil { return Plan{}, err }
	if err := s.recoverJournals(ctx); err != nil { return Plan{}, err }
	if err := ctx.Err(); err != nil { return Plan{}, err }
	curatedRoot, err := s.resolveNoSymlink(s.MusicRoot, "curated")
	if err != nil { return Plan{}, err }
	nonCuratedRoot, err := s.resolveNoSymlink(s.MusicRoot, "non-curated")
	if err != nil { return Plan{}, err }
	for _,partitionRoot:=range []string{curatedRoot,nonCuratedRoot}{
		info,statErr:=os.Lstat(partitionRoot)
		if os.IsNotExist(statErr){continue}
		if statErr!=nil{return Plan{},statErr}
		if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{return Plan{},errors.New("music partition root must be a real directory")}
	}
	curatedArtists, err := artistDirectories(curatedRoot)
	if err != nil && !os.IsNotExist(err) { return Plan{}, fmt.Errorf("inventory curated artist folders: %w", err) }
	nonCuratedArtists, err := artistDirectories(nonCuratedRoot)
	if err != nil && !os.IsNotExist(err) { return Plan{}, fmt.Errorf("inventory non-curated artist folders: %w", err) }

	plan := Plan{CreatedAt: time.Now().UTC().Format(time.RFC3339), Operations: []Operation{}, ArtworkConflicts: []ArtworkConflict{}, PathConflicts: []PathConflict{}}
	plannedDestinations:=map[string][]string{}
	conflictedDestinations:=map[string]bool{}
	conflictedSources:=map[string]bool{}
	addPathConflict:=func(source,destination,reason string){
		if conflictedSources[source] { return }
		conflictedSources[source]=true
		plan.PathConflicts=append(plan.PathConflicts,PathConflict{Source:source,Destination:destination,Reason:reason})
	}
	for _, track := range s.Tracks {
		if err := ctx.Err(); err != nil { return Plan{}, err }
		sourceRel:=filepath.ToSlash(filepath.Clean(filepath.FromSlash(track.RelativePath)))
		albumTitle:=strings.TrimSpace(track.AlbumTitle)
		artistTitle:=strings.TrimSpace(track.ArtistTitle)
		validComponent:=func(value string)bool{return value!=""&&value!="."&&value!=".."&&filepath.Base(value)==value&&!strings.ContainsAny(value,"/\\")}
		if !track.VerifiedSingle && !validComponent(albumTitle) { continue }
		sourceParts:=strings.Split(sourceRel,"/")
		minimumParts:=4
		if track.VerifiedSingle { minimumParts=3 }
		if len(sourceParts)<minimumParts || (sourceParts[0]!="curated" && sourceParts[0]!="non-curated") || sourceRel=="." || strings.HasPrefix(sourceRel,"../") || s.isExcluded(sourceRel) { continue }
		source,sourceErr:=s.resolveNoSymlink(s.MusicRoot,sourceRel)
		if sourceErr!=nil { continue }
		sourceInfo,statErr:=os.Lstat(source)
		if statErr!=nil||!sourceInfo.Mode().IsRegular()||sourceInfo.Mode()&os.ModeSymlink!=0 { continue }
		currentDir:=filepath.ToSlash(filepath.Dir(filepath.FromSlash(sourceRel)))
		currentAlbumDir:=currentDir
		discDir:=""
		currentLeaf:=filepath.Base(currentDir)
		if isDiscFolder(currentLeaf) {
			discDir=currentLeaf
			currentAlbumDir=filepath.ToSlash(filepath.Dir(filepath.FromSlash(currentDir)))
		}
		currentArtist:=sourceParts[1]
		if artistTitle=="" { artistTitle=currentArtist }
		if !validComponent(artistTitle) { continue }
		currentAlbum:=filepath.Base(filepath.FromSlash(currentAlbumDir))
		artistMatches:=folderComponentMatches(currentArtist,artistTitle)
		albumMatches:=folderComponentMatches(currentAlbum,albumTitle)
		destinationRel := ""
		collisionRenamed := false
		if track.VerifiedSingle {
			singlesDir := filepath.ToSlash(filepath.Join(sourceParts[0], artistTitle, "Singles"))
			if strings.EqualFold(currentDir, singlesDir) {
				continue
			}
			base := filepath.ToSlash(filepath.Join(singlesDir, filepath.Base(filepath.FromSlash(sourceRel))))
			destinationRel, collisionRenamed, err = s.uniqueSingleDestination(base, plannedDestinations)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) { continue }
				return Plan{}, fmt.Errorf("choose verified-single destination for %s: %w", sourceRel, err)
			}
		} else {
			if artistMatches&&albumMatches { continue }
			destinationRel=filepath.ToSlash(filepath.Join(sourceParts[0],artistTitle,albumTitle))
			if discDir!="" { destinationRel=filepath.ToSlash(filepath.Join(filepath.FromSlash(destinationRel),discDir)) }
			destinationRel=filepath.ToSlash(filepath.Join(filepath.FromSlash(destinationRel),filepath.Base(filepath.FromSlash(sourceRel))))
			destination,destErr:=s.resolveNoSymlink(s.MusicRoot,destinationRel)
			if destErr!=nil || s.isExcluded(destinationRel) { continue }
			if _,destStatErr:=os.Lstat(destination);destStatErr==nil {
				addPathConflict(sourceRel,destinationRel,"The expected destination already exists. No file will be overwritten; review the two files and resolve the collision manually.")
				continue
			} else if !os.IsNotExist(destStatErr) { return Plan{},destStatErr }
		}
		if s.isExcluded(destinationRel) { continue }
		if sourceRel == destinationRel { continue }
		destinationKey:=strings.ToLower(filepath.Clean(destinationRel))
		if previousSources,exists:=plannedDestinations[destinationKey];exists {
			conflictedDestinations[destinationKey]=true
			reason:="Multiple catalogue tracks resolve to the same destination path. No move will be applied until the duplicate path mapping is reviewed manually."
			for _,previousSource:=range previousSources { addPathConflict(previousSource,destinationRel,reason) }
			addPathConflict(sourceRel,destinationRel,reason)
			plannedDestinations[destinationKey]=append(previousSources,sourceRel)
			continue
		}
		plannedDestinations[destinationKey]=[]string{sourceRel}
		hash,hashErr:=hashFile(source);if hashErr!=nil{return Plan{},hashErr}
		reason:="The containing folder does not match the indexed artist and/or album title. The original filename and disc subfolder are preserved, and the curated/non-curated partition is unchanged."
		if track.VerifiedSingle {
			reason = "This track belongs to a MusicBrainz release verified as a Single. Move it directly into the artist-level Singles folder; embedded track metadata and artwork remain untouched."
			if collisionRenamed { reason += " The filename was made unique with a numeric suffix because the original name already exists in the destination." }
		}
		op:=Operation{Kind:"move_misplaced_track",Source:sourceRel,Destination:destinationRel,SourceSHA:hash,Reason:reason}
		op.ID=operationID(op)
		plan.Operations=append(plan.Operations,op)
	}
	if len(conflictedDestinations)>0 {
		filtered:=plan.Operations[:0]
		for _,operation:=range plan.Operations {
			if operation.Kind=="move_misplaced_track"&&conflictedDestinations[strings.ToLower(filepath.Clean(operation.Destination))] { continue }
			filtered=append(filtered,operation)
		}
		plan.Operations=filtered
	}

	for _, partition := range []string{"curated","non-curated"} {
		partitionRoot, resolveErr := s.resolveNoSymlink(s.MusicRoot,partition)
		if resolveErr != nil { return Plan{}, resolveErr }
		empty, walkErr := emptyAlbumDirectories(ctx,partitionRoot)
		if walkErr != nil && !os.IsNotExist(walkErr) { return Plan{}, walkErr }
		for _, relative := range empty {
			if s.isExcluded(relative) { continue }
			op := Operation{Kind:"remove_empty_folder",Destination:relative,Reason:"This album-level directory is empty. Only the empty directory itself will be removed; no files are deleted."}
			op.ID = operationID(op)
			plan.Operations = append(plan.Operations,op)
		}
	}
	// A catalogue album whose folder contains no files and which has no live
	// tracks is a stale path owner. Surface it as an explicit catalogue repair
	// operation; never delete the album row or touch any media.
	for _, owner := range s.StaleAlbumOwners {
		if owner.AlbumID <= 0 || strings.TrimSpace(owner.RelativePath) == "" || owner.PathHash == "" { continue }
		relative := filepath.ToSlash(filepath.Clean(filepath.FromSlash(owner.RelativePath)))
		parts := strings.Split(relative, "/")
		if len(parts) < 3 || (parts[0] != "curated" && parts[0] != "non-curated") || s.isExcluded(relative) || strings.HasPrefix(relative, "../") { continue }
		directory, resolveErr := s.resolveNoSymlink(s.MusicRoot, relative)
		if resolveErr != nil { continue }
		hasFiles, inventoryErr := directoryContainsFiles(ctx, directory)
		if inventoryErr != nil || hasFiles { continue }
		if owner.LiveTrackCount != 0 {
			plan.PathConflicts = append(plan.PathConflicts, PathConflict{
				Source:fmt.Sprintf("catalogue album %d", owner.AlbumID), Destination:relative,
				Reason:fmt.Sprintf("This folder contains no files, but catalogue album %d still has %d live track row(s). The path is flagged as a file-integrity issue, but its album entry cannot be cleared automatically until those track rows are reconciled.", owner.AlbumID, owner.LiveTrackCount),
			})
			continue
		}
		op := Operation{Kind:"clear_stale_album_entry", CatalogueAlbumID:owner.AlbumID, CataloguePathHash:owner.PathHash, Destination:relative,
			Reason:fmt.Sprintf("Catalogue album %d claims this folder, but it contains no files and the album has no live catalogue tracks. Retire only the stale path claim; keep the album row and all relationships as a missing tombstone. No media will be deleted.", owner.AlbumID)}
		op.ID = operationID(op)
		plan.Operations = append(plan.Operations, op)
	}
	// Remove non-curated artist directories that have neither a curated
	// counterpart nor any files anywhere in their subtree. Empty nested
	// directories are removed deepest-first; any file (including artwork,
	// hidden files or symlinks) preserves the complete artist folder.
	scheduledEmptyFolders := map[string]bool{}
	for _, existing := range plan.Operations {
		if existing.Kind == "remove_empty_folder" { scheduledEmptyFolders[existing.Destination] = true }
	}
	for artist, nonCuratedPath := range nonCuratedArtists {
		if _, hasCuratedCounterpart := curatedArtists[artist]; hasCuratedCounterpart { continue }
		artistRelative := filepath.ToSlash(filepath.Join("non-curated", artist))
		directories, hasFiles, walkErr := artistDirectoryInventory(ctx, s.MusicRoot, nonCuratedPath)
		if walkErr != nil { return Plan{}, fmt.Errorf("inventory non-curated artist folder %q: %w", artist, walkErr) }
		if hasFiles { continue }
		// An exclusion anywhere below this artist protects the entire tree;
		// otherwise removing the parent could indirectly remove an excluded path.
		excludedSubtree := false
		for _, relative := range directories {
			if s.isExcluded(relative) { excludedSubtree = true; break }
		}
		if excludedSubtree || s.isExcluded(artistRelative) { continue }
		for _, relative := range directories {
			if scheduledEmptyFolders[relative] { continue }
			op := Operation{Kind:"remove_empty_folder", Destination:relative, Reason:"This non-curated artist folder has no curated artist counterpart and contains no files. Empty directories are removed deepest-first; no files are deleted."}
			op.ID = operationID(op)
			plan.Operations = append(plan.Operations, op)
			scheduledEmptyFolders[relative] = true
		}
	}

	for artist, curatedPath := range curatedArtists {
		if s.isExcluded(filepath.ToSlash(filepath.Join("curated",artist))) || s.isExcluded(filepath.ToSlash(filepath.Join("non-curated",artist))) { continue }
		// Do not create a mirror for an artist while this scan has unresolved
		// track-path collisions for that artist; the inventory is not yet stable.
		blockedMirror:=false
		for _,conflict:=range plan.PathConflicts {
			parts:=strings.Split(conflict.Source,"/")
			if len(parts)>1&&parts[1]==artist { blockedMirror=true;break }
		}
		if !blockedMirror {
			for _,operation:=range plan.Operations {
				if operation.Kind!="move_misplaced_track" { continue }
				parts:=strings.Split(operation.Source,"/")
				if len(parts)>1&&parts[1]==artist { blockedMirror=true;break }
			}
		}
		if blockedMirror { continue }
		if err := ctx.Err(); err != nil { return Plan{}, err }
		otherPath, exists := nonCuratedArtists[artist]
		if !exists {
			op := Operation{Kind:"create_artist_mirror", Source:filepath.ToSlash(filepath.Join("curated", artist)), Destination:filepath.ToSlash(filepath.Join("non-curated", artist)), Reason:"A curated artist folder exists without its non-curated mirror."}
			artwork, artworkErr := findArtistArtwork(curatedPath)
			if artworkErr != nil { return Plan{}, artworkErr }
			if artwork != "" {
				sourceRel, _ := filepath.Rel(s.MusicRoot, artwork)
				hash, hashErr := hashFile(artwork)
				if hashErr != nil { return Plan{}, hashErr }
				op.Source = filepath.ToSlash(sourceRel)
				op.SourceSHA = hash
				op.ArtworkName = filepath.Base(artwork)
				op.Width, op.Height = imageDimensions(artwork)
				op.Reason += " The recognized artist artwork will be copied without overwriting an existing file."
			}
			op.ID = operationID(op)
			plan.Operations = append(plan.Operations, op)
			continue
		}
		curatedArtwork, err := findArtistArtwork(curatedPath)
		if err != nil { return Plan{}, err }
		otherArtwork, err := findArtistArtwork(otherPath)
		if err != nil { return Plan{}, err }
		if curatedArtwork != "" && otherArtwork == "" {
			op, opErr := artworkCopyOperation(s.MusicRoot,curatedArtwork,filepath.Join("non-curated",artist))
			if opErr != nil { return Plan{}, opErr }
			plan.Operations = append(plan.Operations,op)
			continue
		}
		if curatedArtwork == "" && otherArtwork != "" {
			op, opErr := artworkCopyOperation(s.MusicRoot,otherArtwork,filepath.Join("curated",artist))
			if opErr != nil { return Plan{}, opErr }
			plan.Operations = append(plan.Operations,op)
			continue
		}
		if curatedArtwork == "" || otherArtwork == "" { continue }
		leftHash, err := hashFile(curatedArtwork); if err != nil { return Plan{}, err }
		rightHash, err := hashFile(otherArtwork); if err != nil { return Plan{}, err }
		if leftHash == rightHash { continue }
		leftRel, _ := filepath.Rel(s.MusicRoot, curatedArtwork)
		rightRel, _ := filepath.Rel(s.MusicRoot, otherArtwork)
		leftW,leftH := imageDimensions(curatedArtwork); rightW,rightH := imageDimensions(otherArtwork)
		plan.ArtworkConflicts = append(plan.ArtworkConflicts, ArtworkConflict{
			Artist:artist, CuratedPath:filepath.ToSlash(leftRel), OtherPath:filepath.ToSlash(rightRel),
			CuratedSHA:leftHash, OtherSHA:rightHash, CuratedWidth:leftW, CuratedHeight:leftH, OtherWidth:rightW, OtherHeight:rightH,
		})
		for _, choice := range []struct{source,destination,sourceSHA,destinationSHA string; label string}{
			{filepath.ToSlash(leftRel),filepath.ToSlash(rightRel),leftHash,rightHash,"Use curated artwork in non-curated folder."},
			{filepath.ToSlash(rightRel),filepath.ToSlash(leftRel),rightHash,leftHash,"Use non-curated artwork in curated folder."},
		} {
			op:=Operation{Kind:"replace_artist_artwork",Source:choice.source,Destination:choice.destination,SourceSHA:choice.sourceSHA,DestinationSHA:choice.destinationSHA,Reason:choice.label+" The current destination is backed up before replacement."}
			op.ID=operationID(op)
			op.BackupPath=filepath.ToSlash(filepath.Join("folder-repair-backups",fmt.Sprintf("%s-%d.bak",op.ID,time.Now().UTC().UnixNano())))
			plan.Operations=append(plan.Operations,op)
		}
	}
	moveTargets:=map[string]bool{}
	for _,op:=range plan.Operations { if op.Kind=="move_misplaced_track" { moveTargets[filepath.ToSlash(filepath.Dir(filepath.FromSlash(op.Destination)))]=true } }
	filteredOperations:=plan.Operations[:0]
	for _,op:=range plan.Operations {
		if op.Kind=="remove_empty_folder"&&moveTargets[op.Destination] { continue }
		filteredOperations=append(filteredOperations,op)
	}
	plan.Operations=filteredOperations
	sort.Slice(plan.Operations, func(i,j int) bool {
		left, right := plan.Operations[i], plan.Operations[j]
		leftRemoval, rightRemoval := left.Kind == "remove_empty_folder", right.Kind == "remove_empty_folder"
		if leftRemoval != rightRemoval { return leftRemoval }
		if leftRemoval {
			leftDepth := strings.Count(filepath.ToSlash(filepath.Clean(left.Destination)), "/")
			rightDepth := strings.Count(filepath.ToSlash(filepath.Clean(right.Destination)), "/")
			if leftDepth != rightDepth { return leftDepth > rightDepth }
			return left.Destination < right.Destination
		}
		return left.ID < right.ID
	})
	sort.Slice(plan.ArtworkConflicts, func(i,j int) bool { return plan.ArtworkConflicts[i].Artist < plan.ArtworkConflicts[j].Artist })
	sort.Slice(plan.PathConflicts,func(i,j int)bool{if plan.PathConflicts[i].Source==plan.PathConflicts[j].Source{return plan.PathConflicts[i].Destination<plan.PathConflicts[j].Destination};return plan.PathConflicts[i].Source<plan.PathConflicts[j].Source})
	hashInput, _ := json.Marshal(struct { Operations []Operation; ArtworkConflicts []ArtworkConflict; PathConflicts []PathConflict }{plan.Operations,plan.ArtworkConflicts,plan.PathConflicts})
	sum := sha256.Sum256(hashInput)
	plan.ID = hex.EncodeToString(sum[:16])
	dir, err := s.planDir()
	if err != nil { return Plan{}, err }
	encoded, err := json.Marshal(plan)
	if err != nil { return Plan{}, err }
	tmp, err := os.CreateTemp(dir, ".plan-*")
	if err != nil { return Plan{}, err }
	tmpName := tmp.Name()
	defer func(){ _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0600); err != nil { _ = tmp.Close(); return Plan{}, err }
	if _, err := tmp.Write(encoded); err != nil { _ = tmp.Close(); return Plan{}, err }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return Plan{}, err }
	if err := tmp.Close(); err != nil { return Plan{}, err }
	if err := os.Rename(tmpName, filepath.Join(dir, plan.ID+".json")); err != nil { return Plan{}, err }
	if err:=syncDirectory(dir);err!=nil{return Plan{},err}
	return plan, nil
}

// SelectedOperations reads and validates the immutable operation selection before
// filesystem changes begin. The catalogue handler uses this to preflight unique
// path hashes while the database rows are locked.
func (s Service) SelectedOperations(planID string, selected []string) ([]Operation, error) {
	if err := s.validateRoots(); err != nil { return nil, err }
	if len(planID) != 32 || strings.Trim(planID, "0123456789abcdef") != "" { return nil, errors.New("invalid folder repair plan ID") }
	if len(selected) == 0 || len(selected) > 10000 { return nil, errors.New("select at least one folder repair operation") }
	selectedSet := make(map[string]bool, len(selected))
	for _, id := range selected {
		if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" || selectedSet[id] { return nil, errors.New("invalid or duplicate folder repair operation ID") }
		selectedSet[id] = true
	}
	dir, err := s.planDir()
	if err != nil { return nil, err }
	planPath := filepath.Join(dir, planID+".json")
	info, err := os.Lstat(planPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return nil, ErrStalePlan }
	data, err := os.ReadFile(planPath)
	if err != nil { return nil, err }
	var plan Plan
	if err := json.Unmarshal(data, &plan); err != nil || plan.ID != planID { return nil, ErrStalePlan }
	operations := make(map[string]Operation, len(plan.Operations))
	for _, op := range plan.Operations { operations[op.ID] = op }
	for id := range selectedSet {
		if _, ok := operations[id]; !ok { return nil, errors.New("selected operation does not belong to this repair plan") }
	}
	out := make([]Operation, 0, len(selectedSet))
	for _, op := range plan.Operations {
		if selectedSet[op.ID] { out = append(out, op) }
	}
	if len(out) != len(selectedSet) { return nil, ErrStalePlan }
	return out, nil
}

func (s Service) Apply(ctx context.Context, planID string, selected []string) (ApplyResult, error) {
	unlock:=s.lock()
	defer unlock()
	if err := s.validateRoots(); err != nil { return ApplyResult{}, err }
	if err := s.recoverJournals(ctx); err != nil { return ApplyResult{}, err }
	if len(planID) != 32 || strings.Trim(planID, "0123456789abcdef") != "" { return ApplyResult{}, errors.New("invalid folder repair plan ID") }
	if len(selected) == 0 || len(selected) > 10000 { return ApplyResult{}, errors.New("select at least one folder repair operation") }
	selectedSet := make(map[string]bool,len(selected))
	for _, id := range selected {
		if len(id) != 32 || strings.Trim(id,"0123456789abcdef") != "" || selectedSet[id] { return ApplyResult{}, errors.New("invalid or duplicate folder repair operation ID") }
		selectedSet[id] = true
	}
	dir, err := s.planDir()
	if err != nil { return ApplyResult{}, err }
	planPath := filepath.Join(dir,planID+".json")
	info, err := os.Lstat(planPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return ApplyResult{}, ErrStalePlan }
	data, err := os.ReadFile(planPath)
	if err != nil { return ApplyResult{}, err }
	var plan Plan
	if err := json.Unmarshal(data,&plan); err != nil || plan.ID != planID { return ApplyResult{}, ErrStalePlan }
	operations := make(map[string]Operation,len(plan.Operations))
	for _, op := range plan.Operations { operations[op.ID] = op }
	for id := range selectedSet { if _, ok := operations[id]; !ok { return ApplyResult{}, errors.New("selected operation does not belong to this repair plan") } }

	journalDirectory,err:=s.journalDir()
	if err!=nil{return ApplyResult{},err}
	journalPath:=filepath.Join(journalDirectory,planID+".json")
	journal:=applyJournal{PlanID:planID,Started:[]Operation{},CreatedAt:time.Now().UTC().Format(time.RFC3339)}
	if err:=s.writeJournal(journalPath,journal);err!=nil{return ApplyResult{},err}
	result := ApplyResult{Applied:[]string{}}
	rollback := func() {
		if rollbackErr:=s.rollbackOperations(journal.Started);rollbackErr==nil{_=os.Remove(journalPath)}
	}
	// Retire stale catalogue path claims before moving tracks into those
	// folders. Otherwise a later move in the same plan would make the folder
	// non-empty before its catalogue-only operation is revalidated.
	orderedOperations := make([]Operation, 0, len(selectedSet))
	for _, op := range plan.Operations { if selectedSet[op.ID] && op.Kind == "clear_stale_album_entry" { orderedOperations = append(orderedOperations, op) } }
	for _, op := range plan.Operations { if selectedSet[op.ID] && op.Kind != "clear_stale_album_entry" { orderedOperations = append(orderedOperations, op) } }
	for _, op := range orderedOperations {
		if err := ctx.Err(); err != nil { rollback(); return ApplyResult{}, err }
		if s.isExcluded(op.Source) || s.isExcluded(op.Destination) { rollback(); return ApplyResult{}, ErrStalePlan }
		destination, err := s.resolveNoSymlink(s.MusicRoot,op.Destination)
		if err != nil { rollback(); return ApplyResult{}, err }
		// Validate the full precondition set before journaling this operation.
		// A stale plan must never cause recovery to undo a change that this
		// apply invocation did not make.
		switch op.Kind {
		case "clear_stale_album_entry":
			hasFiles, inventoryErr := directoryContainsFiles(ctx, destination)
			if inventoryErr != nil || hasFiles { rollback(); return ApplyResult{}, ErrStalePlan }
		case "remove_empty_folder", "replace_artist_artwork":
			if _, err := os.Lstat(destination); err != nil { rollback(); return ApplyResult{}, ErrStalePlan }
		default:
			if _, err := os.Lstat(destination); err == nil { rollback(); return ApplyResult{}, ErrStalePlan } else if !os.IsNotExist(err) { rollback(); return ApplyResult{}, err }
		}
		if op.Kind == "create_artist_mirror" && op.SourceSHA == "" {
			sourceDir, resolveErr := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if resolveErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			sourceInfo, statErr := os.Lstat(sourceDir)
			if statErr != nil || !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
		}
		if op.SourceSHA != "" {
			source, err := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if err != nil { rollback(); return ApplyResult{}, err }
			sourceInfo, err := os.Lstat(source)
			if err != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			hash, err := hashFile(source)
			if err != nil || hash != op.SourceSHA { rollback(); return ApplyResult{}, ErrStalePlan }
		}
		// Persist intent immediately before the first possible mutation.
		journal.Started=append(journal.Started,op)
		if err:=s.writeJournal(journalPath,journal);err!=nil{rollback();return ApplyResult{},err}
		if op.Kind == "clear_stale_album_entry" {
			// The catalogue handler performs the guarded SQL tombstone update
			// inside its transaction. The filesystem is deliberately untouched.
			result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
			continue
		}
		if op.Kind == "remove_empty_folder" {
			info, statErr := os.Lstat(destination)
			if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			entries, readErr := os.ReadDir(destination)
			if readErr != nil || len(entries) != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			if err := os.Remove(destination); err != nil { rollback(); return ApplyResult{}, err }
			if err:=syncDirectory(filepath.Dir(destination));err!=nil{rollback();return ApplyResult{},err}
			result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
			continue
		}
		if op.Kind == "replace_artist_artwork" {
			source, sourceErr := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if sourceErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			sourceInfo, sourceStatErr := os.Lstat(source)
			if sourceStatErr != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			sourceHash, sourceHashErr := hashFile(source)
			if sourceHashErr != nil || sourceHash != op.SourceSHA { rollback(); return ApplyResult{}, ErrStalePlan }
			destinationInfo, destinationStatErr := os.Lstat(destination)
			if destinationStatErr != nil || !destinationInfo.Mode().IsRegular() || destinationInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			destinationHash, destinationHashErr := hashFile(destination)
			if destinationHashErr != nil || destinationHash != op.DestinationSHA { rollback(); return ApplyResult{}, ErrStalePlan }
			backup, backupErr := s.resolveNoSymlink(s.DataRoot,op.BackupPath)
			if backupErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			if err:=os.MkdirAll(filepath.Dir(backup),0700);err!=nil { rollback(); return ApplyResult{}, err }
			if _,err:=os.Lstat(backup);err==nil { rollback(); return ApplyResult{}, ErrStalePlan } else if !os.IsNotExist(err) { rollback(); return ApplyResult{}, err }
			if err:=copyNoFollow(destination,backup,op.DestinationSHA);err!=nil { rollback(); return ApplyResult{}, err }
			if err:=replaceNoFollow(source,destination,op.SourceSHA,op.DestinationSHA);err!=nil { rollback(); return ApplyResult{}, err }
			result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
			continue
		}
		if op.Kind == "move_misplaced_track" {
			source, resolveErr := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if resolveErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			sourceInfo, statErr := os.Lstat(source)
			if statErr != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			hash, hashErr := hashFile(source)
			if hashErr != nil || hash != op.SourceSHA { rollback(); return ApplyResult{}, ErrStalePlan }
			missing := []string{}
			for current:=filepath.Dir(destination); current!=s.MusicRoot && current!="" && current!="."; current=filepath.Dir(current) {
				if _, parentErr := os.Lstat(current); parentErr == nil { break } else if !os.IsNotExist(parentErr) { rollback(); return ApplyResult{}, parentErr }
				missing=append(missing,current)
			}
			for i:=len(missing)-1;i>=0;i-- {
				if err:=os.Mkdir(missing[i],0755);err!=nil { rollback(); return ApplyResult{}, err }
			}
			if err := os.Rename(source,destination); err != nil { rollback(); return ApplyResult{}, err }
			if err:=syncDirectory(filepath.Dir(source));err!=nil{rollback();return ApplyResult{},err}
			if err:=syncDirectory(filepath.Dir(destination));err!=nil{rollback();return ApplyResult{},err}
			result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
			continue
		}
		if op.Kind == "copy_artist_artwork" {
			source, resolveErr := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if resolveErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			sourceInfo, statErr := os.Lstat(source)
			if statErr != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 { rollback(); return ApplyResult{}, ErrStalePlan }
			hash, hashErr := hashFile(source)
			if hashErr != nil || hash != op.SourceSHA { rollback(); return ApplyResult{}, ErrStalePlan }
			if err := copyNoFollow(source,destination,op.SourceSHA); err != nil { rollback(); return ApplyResult{}, err }
			result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
			continue
		}
		if op.Kind != "create_artist_mirror" { rollback(); return ApplyResult{}, errors.New("unsupported folder repair operation") }
		// Create the artist mirror as a new directory. Track each directory
		// created by this operation so a later failure can remove only empty
		// directories created by this apply, never existing library folders.
		missing := []string{}
		for current:=destination; current!=s.MusicRoot && current!="" && current!="."; current=filepath.Dir(current) {
			if _, statErr := os.Lstat(current); statErr == nil { break } else if !os.IsNotExist(statErr) { rollback(); return ApplyResult{}, statErr }
			missing = append(missing,current)
		}
		for i:=len(missing)-1;i>=0;i-- {
			if err := os.Mkdir(missing[i],0755); err != nil { rollback(); return ApplyResult{}, err }
		}
		if op.SourceSHA != "" {
			source, resolveErr := s.resolveNoSymlink(s.MusicRoot,op.Source)
			if resolveErr != nil { rollback(); return ApplyResult{}, ErrStalePlan }
			artworkTarget := filepath.Join(destination,op.ArtworkName)
			if err := copyNoFollow(source,artworkTarget,op.SourceSHA); err != nil { rollback(); return ApplyResult{}, err }
		}
		result.Applied=append(result.Applied,op.ID)
			result.Operations=append(result.Operations,op)
	}
	if err:=os.Remove(journalPath);err!=nil{return ApplyResult{},fmt.Errorf("repairs applied but recovery journal could not be cleared: %w",err)}
	if err:=syncDirectory(journalDirectory);err!=nil{return ApplyResult{},fmt.Errorf("repairs applied but recovery journal removal could not be persisted: %w",err)}
	return result,nil
}

// RollbackApplied restores only the filesystem moves from a just-completed
// apply. It is used when the caller cannot commit the matching catalogue paths.
func (s Service) RollbackApplied(operations []Operation) error {
	unlock := s.lock()
	defer unlock()
	return s.rollbackOperations(operations)
}

func isDiscFolder(name string) bool {
	value:=strings.ToLower(strings.TrimSpace(name))
	value=strings.TrimPrefix(value,"disc ")
	value=strings.TrimPrefix(value,"disc")
	value=strings.TrimPrefix(value,"cd ")
	value=strings.TrimPrefix(value,"cd")
	value=strings.TrimSpace(value)
	if value=="" { return false }
	for _,r:=range value { if r<'0'||r>'9' { return false } }
	return true
}

func artworkCopyOperation(root,source,destinationDir string)(Operation,error){
	sourceHash,err:=hashFile(source);if err!=nil{return Operation{},err}
	sourceRelative,err:=filepath.Rel(root,source);if err!=nil{return Operation{},err}
	op:=Operation{
		Kind:"copy_artist_artwork",
		Source:filepath.ToSlash(sourceRelative),
		Destination:filepath.ToSlash(filepath.Join(destinationDir,filepath.Base(source))),
		ArtworkName:filepath.Base(source),
		SourceSHA:sourceHash,
		Reason:"Copy recognized artist artwork into the matching artist folder without overwriting existing files.",
	}
	op.Width,op.Height=imageDimensions(source)
	op.ID=operationID(op)
	return op,nil
}

func directoryContainsFiles(ctx context.Context, directory string) (bool, error) {
	info, err := os.Lstat(directory)
	if os.IsNotExist(err) { return false, nil }
	if err != nil { return false, err }
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return true, errors.New("stale album path is not a real directory") }
	hasFiles := false
	err = filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if err := ctx.Err(); err != nil { return err }
		if path == directory { return nil }
		entryInfo, statErr := os.Lstat(path)
		if statErr != nil { return statErr }
		if entryInfo.Mode()&os.ModeSymlink != 0 { return errors.New("stale album folder contains a symlink") }
		if !entryInfo.IsDir() { hasFiles = true; return filepath.SkipAll }
		return nil
	})
	if errors.Is(err, filepath.SkipAll) { return true, nil }
	return hasFiles, err
}

func emptyAlbumDirectories(ctx context.Context,root string)([]string,error){
	absolute,err:=filepath.Abs(root);if err!=nil{return nil,err}
	var empty []string
	err=filepath.WalkDir(absolute,func(path string,entry os.DirEntry,walkErr error)error{
		if walkErr!=nil{return walkErr}
		if err:=ctx.Err();err!=nil{return err}
		if !entry.IsDir()||entry.Type()&os.ModeSymlink!=0{return nil}
		if path==absolute{return nil}
		if strings.HasPrefix(entry.Name(),"."){return filepath.SkipDir}
		relative,relErr:=filepath.Rel(filepath.Dir(absolute),path)
		if relErr!=nil{return relErr}
		depth:=len(strings.Split(filepath.Clean(path),string(filepath.Separator)))-len(strings.Split(filepath.Clean(absolute),string(filepath.Separator)))
		if depth!=2{return nil} // Only album-level folders are candidates; never prune arbitrary nested directories.
		children,readErr:=os.ReadDir(path)
		if readErr!=nil{return readErr}
		if len(children)==0{empty=append(empty,filepath.ToSlash(relative))}
		return nil
	})
	sort.Strings(empty)
	return empty,err
}

func artistDirectoryInventory(ctx context.Context, musicRoot, artistPath string) ([]string, bool, error) {
	var directories []string
	hasFiles := false
	err := filepath.WalkDir(artistPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if err := ctx.Err(); err != nil { return err }
		info, err := os.Lstat(path)
		if err != nil { return err }
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			hasFiles = true
			return nil
		}
		relative, err := filepath.Rel(musicRoot, path)
		if err != nil { return err }
		directories = append(directories, filepath.ToSlash(relative))
		return nil
	})
	if err != nil { return nil, false, err }
	sort.Slice(directories, func(i, j int) bool {
		leftDepth := strings.Count(directories[i], "/")
		rightDepth := strings.Count(directories[j], "/")
		if leftDepth != rightDepth { return leftDepth > rightDepth }
		return directories[i] < directories[j]
	})
	return directories, hasFiles, nil
}

func artistDirectories(root string) (map[string]string,error) {
	out:=map[string]string{}
	entries,err:=os.ReadDir(root)
	if err!=nil{return out,err}
	for _,entry:=range entries{
		if !entry.IsDir() || entry.Type()&os.ModeSymlink!=0 { continue }
		path:=filepath.Join(root,entry.Name())
		info,err:=os.Lstat(path);if err!=nil{return nil,err}
		if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{return nil,errors.New("artist folder contains an unsafe filesystem entry")}
		out[entry.Name()]=path
	}
	return out,nil
}

func findArtistArtwork(dir string)(string,error){
	entries,err:=os.ReadDir(dir);if err!=nil{return "",err}
	for _,entry:=range entries{
		name:=strings.ToLower(entry.Name())
		if name!="artist.jpg"&&name!="artist.jpeg"&&name!="artist.png" {continue}
		if entry.Type()&os.ModeSymlink!=0 || entry.IsDir(){return "",errors.New("artist artwork must be a regular file")}
		path:=filepath.Join(dir,entry.Name())
		info,err:=os.Lstat(path);if err!=nil{return "",err}
		if !info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0{return "",errors.New("artist artwork must be a regular file")}
		return path,nil
	}
	return "",nil
}

func imageDimensions(path string)(int,int){
	file,err:=os.Open(path);if err!=nil{return 0,0};defer func(){_=file.Close()}()
	config,_,err:=image.DecodeConfig(file);if err!=nil{return 0,0};return config.Width,config.Height
}

func operationID(op Operation)string{
	var data []byte
	if op.CatalogueAlbumID > 0 || op.CataloguePathHash != "" {
		data,_=json.Marshal(struct{Kind,Source,Destination,ArtworkName,SourceSHA,DestinationSHA,CataloguePathHash string; CatalogueAlbumID int64}{op.Kind,op.Source,op.Destination,op.ArtworkName,op.SourceSHA,op.DestinationSHA,op.CataloguePathHash,op.CatalogueAlbumID})
	} else {
		// Preserve the established IDs for existing repair operations. Their
		// deterministic ordering is used when resolving filename collisions.
		data,_=json.Marshal(struct{Kind,Source,Destination,ArtworkName,SourceSHA,DestinationSHA string}{op.Kind,op.Source,op.Destination,op.ArtworkName,op.SourceSHA,op.DestinationSHA})
	}
	sum:=sha256.Sum256(data);return hex.EncodeToString(sum[:16])
}

func hashFile(path string)(string,error){
	file,err:=os.Open(path);if err!=nil{return "",err};defer func(){_=file.Close()}()
	hash:=sha256.New();if _,err:=io.Copy(hash,file);err!=nil{return "",err}
	return hex.EncodeToString(hash.Sum(nil)),nil
}

func replaceNoFollow(source,destination,expectedSourceSHA,expectedDestinationSHA string)error{
	sourceInfo,err:=os.Lstat(source)
	if err!=nil||!sourceInfo.Mode().IsRegular()||sourceInfo.Mode()&os.ModeSymlink!=0{return errors.New("replacement source is not a regular file")}
	destinationInfo,err:=os.Lstat(destination)
	if err!=nil||!destinationInfo.Mode().IsRegular()||destinationInfo.Mode()&os.ModeSymlink!=0{return ErrStalePlan}
	currentHash,err:=hashFile(destination)
	if err!=nil||currentHash!=expectedDestinationSHA{return ErrStalePlan}
	in,err:=os.Open(source);if err!=nil{return err};defer func(){_=in.Close()}()
	opened,err:=in.Stat();if err!=nil||!os.SameFile(sourceInfo,opened){return ErrStalePlan}
	afterOpen,err:=os.Lstat(source)
	if err!=nil||afterOpen.Mode()&os.ModeSymlink!=0||!os.SameFile(opened,afterOpen){return ErrStalePlan}
	temp,err:=os.CreateTemp(filepath.Dir(destination),".explo-folder-repair-replace-*");if err!=nil{return err}
	tempPath:=temp.Name();defer func(){_=os.Remove(tempPath)}()
	if err:=temp.Chmod(opened.Mode().Perm());err!=nil{_=temp.Close();return err}
	hash:=sha256.New()
	if _,err:=io.Copy(io.MultiWriter(temp,hash),in);err!=nil{_=temp.Close();return err}
	if hex.EncodeToString(hash.Sum(nil))!=expectedSourceSHA{_=temp.Close();return ErrStalePlan}
	if err:=temp.Sync();err!=nil{_=temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	currentInfo,err:=os.Lstat(destination)
	if err!=nil||!os.SameFile(destinationInfo,currentInfo){return ErrStalePlan}
	if err:=os.Rename(tempPath,destination);err!=nil{return err}
	return syncDirectory(filepath.Dir(destination))
}

func copyNoFollow(source,destination,expectedSHA string)error{
	before,err:=os.Lstat(source)
	if err!=nil||!before.Mode().IsRegular()||before.Mode()&os.ModeSymlink!=0{return errors.New("repair source is not a regular file")}
	in,err:=os.Open(source);if err!=nil{return err};defer func(){_=in.Close()}()
	opened,err:=in.Stat();if err!=nil||!opened.Mode().IsRegular()||!os.SameFile(before,opened){return errors.New("repair source changed while opening")}
	after,err:=os.Lstat(source);if err!=nil||after.Mode()&os.ModeSymlink!=0||!os.SameFile(opened,after){return errors.New("repair source changed while opening")}
	temp,err:=os.CreateTemp(filepath.Dir(destination),".explo-folder-repair-*");if err!=nil{return err}
	tempPath:=temp.Name()
	defer func(){_=os.Remove(tempPath)}()
	if err:=temp.Chmod(opened.Mode().Perm());err!=nil{_=temp.Close();return err}
	hash:=sha256.New()
	if _,err:=io.Copy(io.MultiWriter(temp,hash),in);err!=nil{_=temp.Close();return err}
	if hex.EncodeToString(hash.Sum(nil))!=expectedSHA{_=temp.Close();return ErrStalePlan}
	if err:=temp.Sync();err!=nil{_=temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	// A hard link is an atomic no-overwrite install on the same filesystem.
	// The temporary file is in the destination directory, so cross-device
	// moves are impossible and a concurrent destination is never replaced.
	if err:=os.Link(tempPath,destination);err!=nil{return err}
	return syncDirectory(filepath.Dir(destination))
}
