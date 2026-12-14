import { Component } from '@angular/core';
import { RouterOutlet, RouterLink } from '@angular/router';
import { Icon } from '../../shared/components/icon/icon';

@Component({
  selector: 'app-auth-layout',
  standalone: true,
  imports: [RouterOutlet, RouterLink, Icon],
  templateUrl: './auth-layout.html',
})
export class AuthLayout {}
