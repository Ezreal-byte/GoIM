package desktop

import (
	"context"
	"path"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
	"goim/internal/shareclient"
)

type memberProjectResult struct {
	page     shareclient.Page
	location string
	err      error
}
type memberProjectView struct {
	sort                  panelTableSort
	id, address, location string
	version               uint64
	checked               map[string]bool
	batchUnlock           bool
	ctx                   context.Context
	cancel                context.CancelFunc
	client                *shareclient.Client
	results               chan memberProjectResult
	invalidate            func()
	page                  shareclient.Page
	password              ui.Field
	busy                  bool
	status, problem       string
}

func (p *Panels) closeMemberProject() {
	p.shareBatch = nil
	p.shareUnlock = nil
	p.dismissMemberProject()
}
func (p *Panels) backMemberProject() {
	v := p.memberProject
	if v.page.ParentURL == "" {
		p.closeMemberProject()
	} else {
		v.list(v.page.ParentURL, "", path.Dir(v.location))
	}
}

func (p *Panels) dismissMemberProject() {
	if v := p.memberProject; v != nil {
		v.cancel()
		v.client.Close()
		v.password.SetText("")
		p.memberProject = nil
	}
}
func (p *Panels) openMemberProject(file domain.File) {
	p.dismissMemberProject()
	client, err := shareclient.New(file.MemberURL)
	if err != nil {
		p.setShareToast("无法打开共享页面", i18n.T(err.Error()), components.ToastError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v := &memberProjectView{id: file.ID, version: file.ShareVersion, address: file.MemberURL, ctx: ctx, cancel: cancel, client: client, results: make(chan memberProjectResult, 1), invalidate: p.invalidate, checked: make(map[string]bool)}
	v.password.Secure = true
	p.memberProject = v
	p.shareMenu = shareMenuState{}
	v.list("", "", "")
}
func (v *memberProjectView) run(status string, work func() memberProjectResult) {
	if v.busy {
		return
	}
	v.busy = true
	v.problem = ""
	v.status = status
	go func() {
		result := work()
		select {
		case <-v.ctx.Done():
		case v.results <- result:
			if v.invalidate != nil {
				v.invalidate()
			}
		}
	}()
}
func (v *memberProjectView) list(ref, password, location string) {
	v.run("正在读取共享目录…", func() memberProjectResult {
		page, err := v.client.List(v.ctx, ref, password)
		return memberProjectResult{page: page, location: location, err: err}
	})
}
func (v *memberProjectView) refresh() {
	ref, location, subdir := v.page.Path, v.location, v.page.ParentURL != ""
	v.run("正在读取共享目录…", func() memberProjectResult {
		page, err := v.client.List(v.ctx, ref, "")
		if err != nil && subdir && v.ctx.Err() == nil {
			page, err = v.client.List(v.ctx, "", "")
		}
		return memberProjectResult{page: page, location: location, err: err}
	})
}

func (p *Panels) drawMemberProject(theme ui.Theme, width float32, entry panelShareEntry, submit func(domain.Command)) {
	v := p.memberProject
	refocusPassword := false
	select {
	case result := <-v.results:
		v.busy = false
		v.status = ""
		if result.err != nil {
			v.problem = i18n.T(result.err.Error())
			refocusPassword = v.page.Locked
		}
		if result.page.Path != "" {
			if result.page.Path != v.page.Path {
				clear(v.checked)
			}
			if len(v.checked) > 0 {
				selected := make(map[string]bool)
				for _, e := range result.page.Items {
					if v.checked[e.URL] {
						selected[e.URL] = true
					}
				}
				v.checked = selected
			}
			v.page = result.page
			v.sortItems()
			v.location = result.location
			if v.page.ParentURL == "" {
				v.location = v.page.Title
			} else if v.page.Current != "" {
				v.location = path.Join(path.Dir(v.location), v.page.Current)
			}
		}
		if v.batchUnlock && result.err == nil && result.page.Path != "" && !result.page.Locked {
			p.shareBatch = append(p.shareBatch, v.selection(result.page.Whole()))
			p.continueShareBatch(submit)
			if p.invalidate != nil {
				p.invalidate()
			}
			return
		}
	default:
	}
	if !v.busy && v.version != entry.file.ShareVersion {
		v.version = entry.file.ShareVersion
		if v.page.Path != "" {
			v.refresh()
		}
	}
	location := v.location
	if location == "" {
		location = entry.title
	}
	ui.Part("member-folder")
	ui.Column().FillWidth().Grow(1).MinHeight(0).PadSides(8, 0, 0, 0).Gap(8).Children(func() {
		header := func() {
			drawShareFolderHeading(p.ids.shareLocation, location, v.busy && v.page.ParentURL != "", p.backMemberProject)
		}
		actions := func() {
			available := !v.busy && !v.page.Locked && len(v.page.Items) > 0
			all := available && len(v.checked) == len(v.page.Items)
			ui.Part("select-all")
			if ui.Button(shareSelectAllLabel(all)).Small().Outline().Disabled(!available).Clicked() {
				clear(v.checked)
				if !all {
					for _, item := range v.page.Items {
						v.checked[item.URL] = true
					}
				}
			}
			ui.Part("download-selected")
			if ui.Button(downloadSelectedLabel(len(v.checked))).Small().Outline().Disabled(!available || len(v.checked) == 0).Clicked() {
				var batch []domain.ShareDownload
				for _, item := range v.page.Items {
					if v.checked[item.URL] {
						batch = append(batch, v.selection(item))
					}
				}
				p.submitShareBatch(batch, submit)
			}
			whole := v.page.Whole()
			ui.Part("download-folder")
			if ui.Button(i18n.T("下载整个文件夹")).Small().Outline().Disabled(v.busy || v.page.Locked || !whole.Folder || v.page.Path == "").Clicked() {
				p.submitShareBatch([]domain.ShareDownload{v.selection(whole)}, submit)
			}
			ui.Part("reload-directory")
			if ui.Button(i18n.T("刷新")).Small().Outline().Disabled(v.busy).Clicked() {
				v.refresh()
			}
		}
		if v.page.Locked || entry.file.ShareProtected && v.page.Path == "" {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(header)
		} else if width >= theme.Metrics.ScaledText(700) {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() { header(); actions() })
		} else {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(header)
			ui.Part("project-downloads")
			ui.Flow().FillWidth().Gap(6).Children(actions)
		}
		if v.page.Locked {
			ui.Column().FillWidth().Grow(1).MinHeight(0).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Column().FillWidth().MaxWidth(440).Pad(20).Gap(12).Children(func() {
					ui.Row().FillWidth().Justify(ui.Center).Children(func() {
						ui.Paragraph(i18n.T("请输入分享密码"), 2).TextCenter().
							FontSize(textSize(26)).LineHeight(textSize(34)).Weight(gfx.WeightSemibold)
					})
					field := ui.TextField(&v.password, i18n.T("分享密码"), i18n.T("分享密码"), ui.WithID(p.ids.sharePasswordField)).
						Icon(Lock).FillWidth().Height(max(48, textSize(16)+20)).FontSize(textSize(16)).AutoFocus()
					if refocusPassword {
						field.RequestFocus()
					}
					if v.problem != "" {
						ui.Wrap(v.problem).Color(theme.Danger)
					}
					if v.busy {
						ui.Text(i18n.T(v.status)).Muted()
					}
					ui.Part("unlock-project")
					unlock := ui.Button(i18n.T("打开共享")).FillWidth().MinHeight(40).Disabled(v.busy || v.password.Text() == "")
					if !v.busy && v.password.Text() != "" && (unlock.Clicked() || field.Submitted()) {
						pass := v.password.Text()
						v.password.SetText("")
						v.list(v.page.Path, pass, v.location)
					}
				})
			})
			return
		}
		if v.problem != "" {
			ui.Wrap(v.problem).Color(theme.Danger)
		}
		if v.busy {
			ui.Text(i18n.T(v.status)).Muted()
		}
		if v.page.Path != "" && len(v.page.Items) == 0 && !v.busy {
			ui.Text(i18n.T("这个文件夹是空的")).Muted()
		}
		sizeWidth, actionsWidth := float32(84), theme.Metrics.ScaledText(148)
		if len(v.page.Items) > 0 {
			ui.Row().FillWidth().Height(panelTableHeadHeight).Gap(10).Items(ui.Center).Children(func() {
				v.sort.header("名称", 0, v.sortItems)
				v.sort.header("大小", sizeWidth, v.sortItems)
				ui.Row().Width(actionsWidth)
			})
		}
		ui.Key(v.page.Path)
		ui.Scroll().FillWidth().Grow(1).AlwaysScrollbars().Children(func() {
			for _, e := range v.page.Items {
				ui.Key(e.URL)
				row := ui.Row().FillWidth().Height(44).PadX(6).Radius(radiusControl).Items(ui.Center).Gap(10)
				if e.Folder {
					row = row.Hover(ui.Look{}.Background(theme.Muted)).
						HitWith(gfx.ID{}, e.Name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipFocus: true})
				}
				row.Children(func() {
					if selectionCheckbox(v.checked[e.URL], e.Name, v.busy) {
						toggleShareSelection(v.checked, e.URL)
					}
					drawFileIcon(theme, fileTypeIcon(domain.File{Name: e.Name, Folder: e.Folder}), 28, 20)
					ui.Text(e.Name).MinWidth(0).Grow(1).Ellipsis()
					ui.Text(e.Size).Width(sizeWidth).Muted().FontSize(textSize(12)).Ellipsis()
					ui.Row().Width(actionsWidth).Gap(4).Justify(ui.End).Items(ui.Center).Children(func() {
						if e.Folder {
							ui.Part("open")
							if ui.Button(i18n.T("打开")).Small().Ghost().Disabled(v.busy).Clicked() {
								v.list(e.URL, "", path.Join(location, e.Name))
							}
						}
						ui.Part("download")
						if ui.Button(i18n.T("下载")).Small().Ghost().Disabled(v.busy).Clicked() {
							p.submitShareBatch([]domain.ShareDownload{v.selection(e)}, submit)
						}
					})
				})
				if e.Folder && row.DoubleClicked() && !v.busy {
					v.list(e.URL, "", path.Join(location, e.Name))
				}
			}
		})
	})
}
